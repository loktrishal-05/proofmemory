// The proof gate: a decision is verified only if its own test fails without the change and passes with it.
import { createHash } from 'node:crypto';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, posix } from 'node:path';
import { git, mapLimit, resolveCommit, runTests, withWorktree } from './run.ts';
import type { TestRun } from './run.ts';
import { checkReceipt, findReceipt, proofRuns, receiptId, receipts, record } from './store.ts';
import type { Receipt, TestFile } from './store.ts';
import { canonicalJson } from './vendor/ledger.ts';
import { safePath } from './vendor/safe-path.ts';
import { redact } from './vendor/security/redact.ts';

const policy = 1;
const maxPatchLength = 200_000;

export type Decision = {
  ruleKey: string;
  claim: string;
  reason: string;
  paths: string[];
  baseSha: string;
  patch: string;
  agent: string;
  flaky?: boolean;
};

export class InvalidInput extends Error {}

class Rejected extends Error {}

class Inconclusive extends Error {}

export const decisionSchema = {
  type: 'object',
  additionalProperties: false,
  required: ['ruleKey', 'claim', 'reason', 'paths', 'baseSha', 'patch', 'agent'],
  properties: {
    ruleKey: { type: 'string', description: 'Stable name for the rule, such as api.error-envelope.' },
    claim: { type: 'string', description: 'The rule in one or two sentences.' },
    reason: { type: 'string', description: 'Why the team follows it.' },
    paths: { type: 'array', items: { type: 'string' }, description: 'Files or folders the change may touch, besides tests.' },
    baseSha: { type: 'string', description: 'Commit the patch applies to.' },
    patch: { type: 'string', description: 'Output of git diff --binary with the change and a node:test test that fails without it.' },
    agent: { type: 'string', description: 'Who proposes it, such as claude_code or codex.' },
    flaky: { type: 'boolean', description: 'True if the test is about a flaky failure. Runs 20 seeds from FLAKE_SEED.' },
  },
};

export function digest(text: string | Buffer) {
  return createHash('sha256').update(text).digest('hex');
}

export function requireText(value: unknown, name: string, limit: number): asserts value is string {
  if (typeof value !== 'string' || !value.trim() || value.includes('\0') || value.length > limit) {
    throw new InvalidInput(`${name} must be text of 1 to ${limit} characters`);
  }
}

export function normalPath(path: string) {
  const clean = posix.normalize(path).replace(/\/$/, '');
  if (path.includes('\\') || path.includes(':') || path.startsWith('/') || clean.split('/').includes('..')) {
    throw new InvalidInput(`Unsafe path: ${path}`);
  }
  return clean;
}

export function matchesPath(paths: string[], path: string) {
  return paths.some(allowed => allowed === '.' || path === allowed || path.startsWith(`${allowed}/`));
}

export function parseDecision(input: unknown): Decision {
  if (!input || typeof input !== 'object' || Array.isArray(input)) {
    throw new InvalidInput('The decision must be a JSON object');
  }
  const value = input as Record<string, unknown>;
  for (const key of Object.keys(value)) {
    if (!Object.hasOwn(decisionSchema.properties, key)) {
      throw new InvalidInput(`Unknown field: ${key}`);
    }
  }
  requireText(value.ruleKey, 'ruleKey', 80);
  requireText(value.claim, 'claim', 500);
  requireText(value.reason, 'reason', 1000);
  requireText(value.agent, 'agent', 80);
  requireText(value.patch, 'patch', maxPatchLength);
  if (!/^[a-z0-9]+(?:[.-][a-z0-9]+)*$/.test(value.ruleKey as string)) {
    throw new InvalidInput('ruleKey must use lowercase letters, digits, dots and dashes');
  }
  if (typeof value.baseSha !== 'string' || !/^[0-9a-f]{40}$/.test(value.baseSha)) {
    throw new InvalidInput('baseSha must be a full 40-character commit');
  }
  if (value.flaky !== undefined && typeof value.flaky !== 'boolean') {
    throw new InvalidInput('flaky must be true or false');
  }
  const paths = value.paths;
  if (!Array.isArray(paths) || paths.length === 0 || paths.length > 50 || !paths.every(path => typeof path === 'string' && path)) {
    throw new InvalidInput('paths must list 1 to 50 files or folders');
  }
  const decision = { ...value, paths: paths.map(normalPath) } as Decision;
  // Refuse rather than edit: a masked patch would no longer be the patch that was tested.
  if (canonicalJson(redact(decision, { legacy: true })) !== canonicalJson(decision)) {
    throw new InvalidInput('The decision seems to contain a secret or a home folder path. Remove it and try again');
  }
  return decision;
}

export function isTest(path: string) {
  return /(?:^|\/)[^/]+\.(?:test|spec)\.[cm]?[jt]s$/.test(path);
}

function count(source: string, pattern: RegExp) {
  return source.match(pattern)?.length ?? 0;
}

// ponytail: counts by pattern, not by parsing. The human who promotes the receipt also reads the test.
function checkTestEdit(path: string, before: string, after: string) {
  const disabled = /\.\s*(?:skip|todo|only)\b|\b(?:skip|todo|only)\s*:|\bx(?:it|test|describe)\s*\(/g;
  if (count(after, disabled) > count(before, disabled)) {
    throw new Rejected(`${path} disables or isolates a test`);
  }
  const assertions = /\bassert(?:\s*\.\s*\w+)*\s*\(|\bexpect\s*\(/g;
  if (count(after, assertions) < count(before, assertions)) {
    throw new Rejected(`${path} removes assertions`);
  }
  const cases = /\b(?:test|it)\s*\(/g;
  if (count(after, cases) < count(before, cases)) {
    throw new Rejected(`${path} removes test cases`);
  }
}

type Change = { path: string; status: string; mode: string; oldMode: string };

export async function applyDiff(dir: string, file: string, mode: '--index' | '--cached', env = process.env) {
  const apply = (path: string) => git(dir, ['apply', mode, '--whitespace=nowarn', '--', path], env);
  try {
    await apply(file);
  } catch (error) {
    // Retry only uniformly converted diffs. Git uses LF headers even for CRLF source files.
    const raw = readFileSync(file, 'latin1');
    if (!raw.includes('\r\n') || /(?<!\r)\n/.test(raw)) {
      throw error;
    }
    const copy = `${dir}.lf.patch`;
    writeFileSync(copy, raw.replaceAll('\r\n', '\n'), 'latin1');
    await apply(copy);
  }
}

async function applyPatch(dir: string, patch: string): Promise<Change[]> {
  const patchFile = `${dir}.patch`;
  writeFileSync(patchFile, patch);
  try {
    await applyDiff(dir, patchFile, '--index');
  } catch {
    throw new Rejected('The patch does not apply to baseSha');
  }
  return stagedChanges(dir);
}

export async function stagedChanges(dir: string, env = process.env) {
  const fields = (await git(dir, ['diff', '--cached', '--raw', '--no-renames', '-z'], env)).split('\0');
  const changes: Change[] = [];
  for (let index = 0; index + 1 < fields.length; index += 2) {
    const [before, mode, , , status] = fields[index]!.split(' ');
    changes.push({ path: fields[index + 1]!, status: status!, mode: mode!, oldMode: before!.slice(1) });
  }
  return changes;
}

export function isProtected(path: string) {
  return /(?:^|\/)(?:\.proofmemory|\.git[^/]*|node_modules)(?:\/|$)/i.test(path);
}

function hasDashSegment(path: string) {
  return path.startsWith('-') || path.includes('/-');
}

async function checkChanges(dir: string, changes: Change[], paths: string[]) {
  const proof: string[] = [];
  let sourceChanges = 0;
  for (const { path, status, mode } of changes) {
    if (mode === '120000' || mode === '160000') {
      throw new Rejected(`${path} is a link or submodule`);
    }
    if (isProtected(path)) {
      throw new Rejected(`${path} is protected`);
    }
    if (!isTest(path)) {
      if (!matchesPath(paths, path)) {
        throw new Rejected(`${path} is outside the declared paths`);
      }
      sourceChanges++;
      continue;
    }
    if (hasDashSegment(path)) {
      throw new Rejected(`${path} has a test path segment starting with a dash`);
    }
    if (status === 'D') {
      throw new Rejected(`${path} is deleted`);
    }
    const before = status === 'A' ? '' : await git(dir, ['show', `HEAD:${path}`]);
    checkTestEdit(path, before, readFileSync(safePath(dir, path), 'utf8'));
    proof.push(path);
  }
  if (proof.length === 0) {
    throw new Rejected('The patch has no test, so nothing proves the decision');
  }
  if (sourceChanges === 0) {
    throw new Rejected('The patch changes only tests, so there is no change to prove');
  }
  return proof;
}

export function writeTests(dir: string, tests: TestFile[]) {
  for (const { path, content } of tests) {
    if (isProtected(path) || !isTest(path) || hasDashSegment(path) || path.includes('\\')) {
      throw new Error('Protected proof test path');
    }
    const target = safePath(dir, path);
    mkdirSync(dirname(target), { recursive: true });
    writeFileSync(target, content);
  }
}

async function existingTests(dir: string) {
  const files = (await git(dir, ['ls-files', '-z'])).split('\0');
  return files.filter(isTest);
}

async function runEach(dir: string, files: string[]) {
  const runs = await mapLimit(files, file => runTests(dir, [file]));
  return new Map(files.map((file, index) => [file, runs[index]!]));
}

function checkSeeds(before: TestRun[], after: TestRun[], flaky: boolean) {
  const broken = [...before, ...after].find(run => run.outcome === 'error');
  if (broken) {
    throw new Inconclusive(`The test did not run properly: ${broken.detail}`);
  }
  if ([...before, ...after].some(run => run.skipped > 0)) {
    throw new Rejected('The proof test skips cases');
  }
  if (after.some(run => run.outcome === 'fail')) {
    const failures = after.filter(run => run.outcome === 'fail').length;
    throw new Rejected(`The test fails with the change in ${failures} of ${after.length} runs`);
  }
  const reproduced = before.filter(run => run.outcome === 'fail').length;
  if (reproduced === 0) {
    throw new Rejected('The test passes without the change, so it proves nothing');
  }
  if (!flaky && reproduced < before.length) {
    throw new Rejected('The test is flaky without the change. Submit it with flaky set to true');
  }
}

export function replaySeeds(receipt: Receipt, strict = false) {
  // With no test files, Node would run the repository's own suite instead.
  if (!Array.isArray(receipt.tests) || !receipt.tests.length || (strict && checkReceipt(receipt))) {
    return [];
  }
  return strict || receipt.flaky ? (receipt.evidence?.withChange ?? []) as { seed: number }[] : [{ seed: 1 }];
}

function outcome(runs: TestRun[]) {
  if (!runs.length || runs.some(run => run.outcome === 'error' || run.skipped > 0)) {
    return 'error';
  }
  return runs.some(run => run.outcome === 'fail') ? 'fail' : 'pass';
}

// Only the patch hash survives submission. Save the comparison now for the read-only share preview.
async function previousProof(repo: string, decision: Decision, id: string, after: string) {
  const versions = [...receipts(repo).values()].filter(({ receipt }) =>
    receipt.ruleKey === decision.ruleKey && receipt.id !== id
  );
  const previous = versions.find(item => item.status === 'shared') ?? versions.findLast(item => item.status === 'verified');
  if (!previous) {
    return;
  }
  const old = previous.receipt;
  async function check(dir: string) {
    if (!old.tests.length) {
      return 'error';
    }
    writeTests(dir, old.tests);
    const files = old.tests.map(test => test.path);
    const runs = await mapLimit(replaySeeds(old), ({ seed }) => runTests(dir, files, seed));
    return outcome(runs);
  }
  // The gate's base checkout already contains the new proof. Start clean for the old one.
  const base = await withWorktree(repo, decision.baseSha, check).catch(() => 'error');
  const changed = await check(after).catch(() => 'error');
  return { id: old.id, base, changed };
}

async function prove(repo: string, decision: Decision, id: string) {
  return withWorktree(repo, decision.baseSha, before => withWorktree(repo, decision.baseSha, async after => {
    const changes = await applyPatch(after, decision.patch);
    const proof = await checkChanges(after, changes, decision.paths);
    const suiteBefore = await runEach(before, await existingTests(before));

    // The same test bytes run on both sides. Only the source differs.
    const tests = proof.map(path => ({ path, content: readFileSync(safePath(after, path), 'utf8') }));
    writeTests(before, tests);
    const seeds = Array.from({ length: proofRuns(decision.flaky) }, (_, index) => index + 1);
    const runsBefore = await mapLimit(seeds, seed => runTests(before, proof, seed));
    const runsAfter = await mapLimit(seeds, seed => runTests(after, proof, seed));
    checkSeeds(runsBefore, runsAfter, decision.flaky ?? false);

    const suiteAfter = await runEach(after, [...suiteBefore.keys()]);
    const alreadyFailing: string[] = [];
    for (const [file, run] of suiteBefore) {
      const now = suiteAfter.get(file)!;
      if (run.outcome !== 'pass') {
        alreadyFailing.push(file);
      } else if (now.outcome !== 'pass') {
        throw new Rejected(`The change breaks ${file}: ${now.detail}`);
      } else if (now.skipped > run.skipped) {
        throw new Rejected(`The change makes ${file} skip cases`);
      }
    }
    const summarize = (runs: TestRun[]) => runs.map((run, index) => ({ seed: seeds[index]!, outcome: run.outcome }));
    const old = await previousProof(repo, decision, id, after);
    return {
      tests,
      evidence: {
        replacement: old && { old, new: { id, base: outcome(runsBefore), changed: outcome(runsAfter) } },
        withoutChange: summarize(runsBefore),
        withChange: summarize(runsAfter),
        failure: runsBefore.find(run => run.outcome === 'fail')!.detail,
        suiteFiles: suiteBefore.size,
        alreadyFailing,
      },
    };
  }));
}

export async function submit(repo: string, input: unknown): Promise<Receipt> {
  const decision = parseDecision(input);
  try {
    await resolveCommit(repo, decision.baseSha);
  } catch {
    throw new InvalidInput('baseSha is not a commit in this repository');
  }
  const { patch, agent, ...claim } = decision;
  const patchHash = digest(patch);
  const id = receiptId({ ...claim, patchHash, policy });
  const known = receipts(repo).get(id);
  if (known && known.status !== 'inconclusive') {
    return known.receipt;
  }
  const facts = {
    id,
    ...claim,
    agent,
    policy,
    patchHash,
    node: process.version,
    platform: process.platform,
    at: new Date().toISOString(),
  };
  // Only append if the same submission is still eligible after testing.
  function save(result: object) {
    const saved = record(repo, { type: 'receipt', ...facts, ...result }, () => {
      const current = receipts(repo).get(id);
      return current?.status === known?.status && current?.receipt.hash === known?.receipt.hash;
    });
    return (saved ?? findReceipt(repo, id)!) as Receipt;
  }
  try {
    const proof = await prove(repo, decision, id);
    return save({ verdict: 'verified', detail: '', ...proof });
  } catch (error) {
    if (error instanceof Rejected) {
      return save({ verdict: 'rejected', detail: error.message, tests: [] });
    }
    if (error instanceof Inconclusive) {
      return save({ verdict: 'inconclusive', detail: error.message, tests: [] });
    }
    throw error;
  }
}
