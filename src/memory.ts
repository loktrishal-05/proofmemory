// Sharing, recall and review. All three trust the ledger, and re-run a receipt's own test to see if it still holds.
import { digest, InvalidInput, matchesPath, normalPath, replaySeeds, writeTests } from './gate.ts';
import { checkMekoError, Meko, MekoUnavailable } from './meko.ts';
import { mapLimit, resolveCommit, runTests, withWorktree } from './run.ts';
import type { TestRun } from './run.ts';
import { receipts, record } from './store.ts';
import type { Receipt } from './store.ts';
import { canonicalJson } from './vendor/ledger.ts';

const idPattern = /PM-[0-9a-f]{16}(?![0-9a-f])/g;

export class PolicyError extends Error {}

function describe({ id, ruleKey, claim, reason, paths, agent }: Receipt) {
  return { id, ruleKey, claim, reason, paths, provenBy: agent };
}

type Replay = TestRun & { casesBySeed?: string[][] };

export async function runProof(dir: string, receipt: Receipt, mode: 'replay' | 'counter' = 'replay'): Promise<Replay> {
  writeTests(dir, receipt.tests);
  const files = receipt.tests.map(test => test.path);
  const seeds = replaySeeds(receipt);
  if (!seeds?.length) {
    return { outcome: 'error', tests: 0, skipped: 0, detail: 'No recorded seeds' };
  }
  const casesBySeed: string[][] = [];
  let result!: TestRun;
  for (const { seed } of seeds) {
    const run = await runTests(dir, files, seed);
    if (run.skipped > 0 && (run.outcome === 'pass' || mode === 'counter')) {
      return { ...run, outcome: 'error', detail: 'The proof test skips cases' };
    }
    if (run.outcome === 'error' || (run.outcome === 'fail' && mode === 'replay')) {
      return run;
    }
    casesBySeed.push(run.passed ?? []);
    // A counterexample is caught only if no later seed errors or skips.
    if (result?.outcome !== 'fail') {
      result = run;
    }
  }
  return { ...result, casesBySeed };
}

export async function replay(repo: string, ref: string, list: Receipt[]) {
  if (list.length === 0) {
    return new Map<string, Replay>();
  }
  const commit = await resolveCommit(repo, ref);
  // Each receipt gets a clean checkout, so one receipt's test files cannot affect another's result.
  const runs = await mapLimit(list, receipt => withWorktree(repo, commit, dir => runProof(dir, receipt)));
  return new Map(list.map((receipt, index) => [receipt.id, runs[index]!]));
}

export function memoryText({ id, claim, reason, paths, ruleKey, agent }: Receipt) {
  return `[${id}] ${claim} Reason: ${reason} Applies to: ${paths.join(', ')}. `
    + `Rule: ${ruleKey}. Proven by a test, submitted by ${agent}.`;
}

export function receiptDetails(repo: string, id: string) {
  const found = receipts(repo).get(id);
  if (!found) {
    throw new PolicyError(`No receipt ${id} in this project`);
  }
  return found;
}

function shareable(repo: string, id: string) {
  const found = receiptDetails(repo, id);
  if (found.status !== 'verified' && found.status !== 'shared') {
    throw new PolicyError(`${id} is ${found.status}, so it cannot be shared`);
  }
  return found;
}

type Confirmation = 'reported' | 'meko';

function alreadyShared(repo: string, id: string) {
  return { id, status: 'shared', confirmedBy: shareable(repo, id).confirmedBy, note: 'Already shared' };
}

function savePromotion(repo: string, id: string, memoryId: string, confirmedBy: Confirmation) {
  const event = { type: 'shared', receiptId: id, memoryId, confirmedBy, at: new Date().toISOString() };
  // Recheck under the ledger lock in case someone revoked the receipt while Meko was responding.
  const saved = record(repo, event, () => shareable(repo, id).status === 'verified');
  if (!saved) {
    return alreadyShared(repo, id);
  }
  const note = confirmedBy === 'meko' ? 'Confirmed in Meko' : 'Recorded as reported. ProofMemory did not check Meko';
  return { id, status: 'shared', confirmedBy, note };
}

// For projects without an API key: the memory was promoted through an agent's own Meko sign-in.
// 'reported' means that nothing here checked it.
export function recordShared(repo: string, id: string, memoryId: string) {
  if (!memoryId.trim()) {
    throw new InvalidInput('A Meko memory ID is required');
  }
  return savePromotion(repo, id, memoryId, 'reported');
}

export async function share(repo: string, id: string, meko: Meko) {
  const { receipt, status } = shareable(repo, id);
  if (status === 'shared') {
    return alreadyShared(repo, id);
  }
  // Look before writing: an earlier try may have reached Meko before its reply was lost.
  const text = memoryText(receipt);
  const find = (promoted: boolean) => meko.findMemory(text, id, receipt.hash, promoted);
  let promoted = await find(true);
  if (!promoted) {
    let memory = await find(false);
    if (!memory) {
      const file = canonicalJson(receipt);
      await meko.putArtifact(`${id}.json`, file);
      await meko.addMemory(text, { receiptId: id, ruleKey: receipt.ruleKey, receiptHash: receipt.hash, artifactHash: digest(file) });
      memory = await find(false);
    }
    if (!memory?.id) {
      throw new PolicyError(`Meko does not list ${id} yet. Nothing was shared. Run the same command again`);
    }
    const failure = String(receipt.evidence?.failure);
    await meko.addTrace(id, `Share ${id}`, text, `Without the change its test failed: ${failure}. With the change it passed.`);
    await meko.promote(String(memory.id));
    promoted = await find(true);
    if (!promoted) {
      throw new PolicyError(`Meko has not confirmed ${id} as shared. Run the same command again`);
    }
  }
  return savePromotion(repo, id, promoted.id, 'meko');
}

type RecallOptions = { paths?: string[]; maxBytes?: number; limit?: number };

export function recallOptions(paths: string[] = [], maxBytes?: number): RecallOptions {
  if (!Array.isArray(paths) || paths.some(path => typeof path !== 'string' || !path.trim() || path.includes('\0'))) {
    throw new InvalidInput('paths must be a list of file paths');
  }
  if (maxBytes !== undefined && (!Number.isSafeInteger(maxBytes) || maxBytes < 0)) {
    throw new InvalidInput('maxBytes must be a non-negative integer');
  }
  return { paths: paths.map(path => normalPath(path.replaceAll('\\', '/'))), maxBytes };
}

type RecallRequest = { query?: string; mekoAnswer?: unknown; ref?: string; paths?: string[]; maxBytes?: number };

export async function recallDecisions(repo: string, request: RecallRequest) {
  const { query, mekoAnswer, ref = 'HEAD', paths, maxBytes } = request;
  if (typeof ref !== 'string' || !ref.trim() || ref.includes('\0')) {
    throw new InvalidInput('ref must be non-empty text');
  }
  const options = recallOptions(paths, maxBytes);
  if ((mekoAnswer === undefined) === (query === undefined)) {
    throw new InvalidInput('Supply exactly one of query and mekoAnswer');
  }
  if (mekoAnswer !== undefined) {
    return recall(repo, mekoAnswer, ref, options);
  }
  if (typeof query !== 'string' || !query.trim()) {
    throw new InvalidInput('query must be non-empty text');
  }
  const answer = await Meko.fromEnvironment().search(query, 20);
  return replayAnswer(repo, answer, ref, options, 'meko');
}

// Caller-supplied JSON cannot attest to its own origin.
export function recall(repo: string, answer: unknown, ref: string, options: RecallOptions | number = {}) {
  return replayAnswer(repo, answer, ref, typeof options === 'number' ? { limit: options } : options, 'caller');
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

async function replayAnswer(repo: string, answer: unknown, ref: string, options: RecallOptions, source: 'meko' | 'caller') {
  const { paths = [], maxBytes, limit = 5 } = options;
  const InvalidAnswer = source === 'meko' ? MekoUnavailable : InvalidInput;
  if (!isObject(answer)) {
    throw new InvalidAnswer('Pass the whole knowledgebase_search answer as a JSON object with a results list');
  }
  checkMekoError('knowledgebase_search', answer);
  if (!Array.isArray(answer.results)) {
    throw new InvalidAnswer('The Meko answer has no results list. Pass the whole answer of knowledgebase_search');
  }
  if (answer.count !== undefined && answer.count !== answer.results.length) {
    throw new InvalidAnswer('The knowledgebase_search count does not match the results list');
  }
  const known = receipts(repo);
  const ids = new Set<string>();
  const inactive = new Set<Receipt>();
  const missing = new Set<string>();
  const standards: string[] = [];
  let ignored = 0;
  for (const [index, result] of answer.results.entries()) {
    if (!isObject(result) || typeof result.chunk_text !== 'string' || !result.chunk_text.trim()
        || (result.metadata_filters !== undefined && !isObject(result.metadata_filters))
        || (result.document_id != null && typeof result.document_id !== 'string')) {
      throw new InvalidAnswer(`Invalid knowledgebase_search result at index ${index}`);
    }
    // Meko only suggests which receipts matter. The rule text always comes from the ledger.
    const mentioned = JSON.stringify(result).match(idPattern) ?? [];
    let shared = false;
    for (const id of mentioned) {
      const local = known.get(id);
      if (!local) {
        missing.add(id);
      } else if (local.status === 'shared') {
        ids.add(id);
        shared = true;
      } else if (local.status === 'revoked' || local.status === 'superseded') {
        inactive.add(local.receipt);
      }
    }
    const isFile = result.metadata_filters && result.metadata_filters.source !== 'memory' && !result.metadata_filters.memory_id
      && typeof result.document_id === 'string' && result.document_id.trim() !== '';
    if (isFile) {
      standards.push(result.chunk_text);
    } else if (!shared) {
      ignored++;
    }
  }
  const suggested = [...ids].map(id => known.get(id)!.receipt);
  const runs = await replay(repo, ref, suggested);
  // Tests take time. Someone may have revoked or replaced a rule meanwhile.
  const current = receipts(repo);
  const passing = [];
  const notTrueHere = [];
  const couldNotCheck = [];
  for (const receipt of suggested) {
    const { id, ruleKey } = receipt;
    const status = current.get(id)?.status;
    if (status !== 'shared') {
      continue;
    }
    const run = runs.get(id)!;
    // Test messages can quote the claim or reason verbatim.
    if (run.outcome === 'fail') {
      notTrueHere.push({ id, ruleKey, why: 'Assertion failed' });
    } else if (run.outcome === 'error') {
      const why = run.skipped > 0 ? 'Proof test skipped cases' : 'Proof test error';
      couldNotCheck.push({ id, ruleKey, why });
    } else {
      passing.push(receipt);
    }
  }

  const eligible = passing.filter(({ id }) => current.get(id)?.status === 'shared');
  const omitted = [];
  if (paths.length) {
    const matches = (receipt: Receipt) => paths.some(path => matchesPath(receipt.paths, path));
    eligible.sort((a, b) => Number(matches(b)) - Number(matches(a)));
  }

  let remaining = maxBytes ?? Infinity;
  function reserve(count: number, bytes: number) {
    if (count >= limit) {
      return 'over the limit';
    }
    if (bytes > remaining) {
      return 'over the byte budget';
    }
    remaining -= bytes;
  }

  const rules = [];
  for (const receipt of eligible) {
    const bytes = Buffer.byteLength(receipt.claim ?? '') + Buffer.byteLength(receipt.reason ?? '');
    const why = reserve(rules.length, bytes);
    if (why) {
      omitted.push({ id: receipt.id, why });
    } else {
      rules.push({ ...describe(receipt), confirmedBy: current.get(receipt.id)!.confirmedBy });
    }
  }
  const withheld = [...inactive, ...suggested.filter(receipt => !eligible.includes(receipt))];
  const excerpts = [];
  for (const [standard, text] of standards.entries()) {
    const quotes = withheld.some(({ claim, reason }) =>
      (claim && text.includes(claim)) || (reason && text.includes(reason))
    );
    const why = quotes ? 'quotes a withheld rule' : reserve(excerpts.length, Buffer.byteLength(text));
    if (!why) {
      excerpts.push(text);
    } else if (maxBytes !== undefined) {
      omitted.push({ standard, why });
    }
  }
  return {
    ref,
    source,
    rules,
    notTrueHere,
    couldNotCheck,
    missingReceiptIds: [...missing],
    nextSteps: missing.size ? ['Synchronise the trusted ledger for this project and retry recall.'] : [],
    omitted,
    approvedStandards: source === 'meko' ? excerpts : [],
    unverifiedGuidance: source === 'caller' ? excerpts : [],
    omittedStandards: standards.length - excerpts.length,
    ignoredWithoutReceipt: ignored,
  };
}

function missingCases(before: string[], after: string[]) {
  const counts = new Map<string, number>();
  for (const name of after) {
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  return before.filter(name => {
    const remaining = counts.get(name) ?? 0;
    counts.set(name, remaining - 1);
    return remaining <= 0;
  });
}

export async function review(repo: string, base: string, head: string) {
  const start = performance.now();
  const active = [...receipts(repo).values()].filter(({ status }) => status === 'verified' || status === 'shared');
  const list = active.map(({ receipt }) => receipt);
  const before = await replay(repo, base, list);
  const after = await replay(repo, head, list.filter(receipt => before.get(receipt.id)!.outcome === 'pass'));
  const findings = [];
  const coverageReduced = [];
  const notTrueAtBase = [];
  const couldNotCheck = [];
  for (const { receipt, confirmedBy } of active) {
    const prior = before.get(receipt.id)!;
    const run = after.get(receipt.id);
    if (prior.outcome === 'fail') {
      notTrueAtBase.push({ ...describe(receipt), why: prior.detail });
    } else if (prior.outcome === 'error') {
      couldNotCheck.push({ ...describe(receipt), why: prior.detail });
    } else if (run && run.outcome !== 'pass') {
      findings.push({ ...describe(receipt), sharedInMeko: confirmedBy === 'meko', confirmedBy, problem: run.detail });
    } else if (run?.casesBySeed) {
      const missing = prior.casesBySeed!.flatMap((names, index) => missingCases(names, run.casesBySeed![index]!));
      if (missing.length) {
        coverageReduced.push({ id: receipt.id, ruleKey: receipt.ruleKey, missing });
      }
    }
  }
  const inconclusive = after.size === 0 && couldNotCheck.length > 0;
  const elapsedMs = Math.round(performance.now() - start);
  return { base, head, elapsedMs, checked: after.size, findings, coverageReduced, notTrueAtBase, couldNotCheck, inconclusive };
}

export function revoke(repo: string, id: string, reason: string) {
  const found = receiptDetails(repo, id);
  if (found.status !== 'revoked') {
    record(repo, { type: 'revoked', receiptId: id, reason, at: new Date().toISOString() });
  }
  const wasShared = found.status === 'shared' || found.status === 'superseded';
  const note = wasShared
    ? 'Recall no longer returns it. Check for a copy under Collective Memory in the Meko portal and delete it'
    : 'Recorded';
  return { id, status: 'revoked', note };
}
