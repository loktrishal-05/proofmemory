// Sharing audits the receipt. Recall and review replay its saved proof.
import { type ContextOptions, packRecall } from './context.ts';
import { digest, InvalidInput, matchesPath, normalPath, replaySeeds, writeTests } from './gate.ts';
import { checkMekoError, Meko, MekoUnavailable } from './meko.ts';
import { mapLimit, resolveCommit, runTests, withWorktree } from './run.ts';
import type { TestRun } from './run.ts';
import { audit, proofRuns, receipts, record } from './store.ts';
import type { Receipt } from './store.ts';
import { canonicalJson } from './vendor/ledger.ts';
import { redact } from './vendor/security/redact.ts';

const idPattern = /PM-[0-9a-f]{16}(?![0-9a-f])/g;
const identifierPattern = /\b[A-Za-z_][A-Za-z0-9_]{4,}\b/g;
const maxLocalReplays = 5;

export class PolicyError extends Error {}

function describe({ id, ruleKey, claim, reason, paths, agent }: Receipt) {
  return { id, ruleKey, claim, reason, paths, provenBy: agent };
}

type Attempt = TestRun & { seed: number };
type Replay = TestRun & { casesBySeed?: string[][]; attempts?: Attempt[] };

export async function runProof(dir: string, receipt: Receipt, mode: 'replay' | 'counter' | 'strict' = 'replay'): Promise<Replay> {
  const seeds = replaySeeds(receipt, mode === 'strict');
  if (!seeds?.length) {
    const detail = mode === 'strict' ? 'Missing or invalid proof evidence' : 'No recorded seeds';
    return { outcome: 'error', tests: 0, skipped: 0, detail };
  }
  writeTests(dir, receipt.tests);
  const files = receipt.tests.map(test => test.path);
  const attempts: Attempt[] = [];
  const casesBySeed: string[][] = [];
  let result!: TestRun;
  for (const { seed } of seeds) {
    const run = await runTests(dir, files, seed);
    if (mode === 'strict') {
      attempts.push({ ...run, seed });
      continue;
    }
    if (run.skipped > 0) {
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
  if (mode === 'strict') {
    const error = attempts.find(run => run.outcome === 'error' || run.skipped > 0);
    const failure = attempts.find(run => run.outcome === 'fail');
    const summary = error ?? failure ?? attempts[0]!;
    return { ...summary, outcome: error ? 'error' : summary.outcome, attempts };
  }
  return { ...result, casesBySeed };
}

export async function replay(repo: string, ref: string, list: Receipt[], strict = false) {
  return replayAt(repo, await resolveCommit(repo, ref), list, strict);
}

async function replayAt(repo: string, commit: string, list: Receipt[], strict = false) {
  // Each receipt gets a clean checkout, so one receipt's test files cannot affect another's result.
  const runs = await mapLimit(list, async (receipt): Promise<Replay> => {
    try {
      return await withWorktree(repo, commit, dir => runProof(dir, receipt, strict ? 'strict' : 'replay'));
    } catch (error) {
      if (!strict) {
        throw error;
      }
      return { outcome: 'error', tests: 0, skipped: 0, detail: 'Could not prepare or run proof' };
    }
  });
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

export function publication(repo: string, id: string, datapackId: string | null, memoryId?: string) {
  const history: ReturnType<typeof receipts> = new Map();
  const check = audit(repo, history);
  if (!check.ok || check.droppedTail) {
    throw new PolicyError(`Ledger audit failed: ${check.reason ?? 'incomplete tail'}`);
  }
  const found = history.get(id);
  if (!found) {
    throw new PolicyError('No such receipt in this project');
  }
  if (found.status !== 'verified' && found.status !== 'shared') {
    throw new PolicyError(`${id} is ${found.status}, so it cannot be shared`);
  }
  const { receipt, status, confirmedBy } = found;
  if (!receipt.tests?.length || typeof receipt.evidence?.failure !== 'string') {
    throw new PolicyError('Cannot preview a publication without its proof test and failure detail');
  }
  if (memoryId !== undefined && !memoryId.trim()) {
    throw new InvalidInput('A Meko memory ID is required');
  }
  const predecessor = [...history.values()].find(item =>
    item.status === 'shared' && item.receipt.ruleKey === receipt.ruleKey && item.receipt.id !== id);
  const text = memoryText(receipt);
  const artifact = { filename: `${id}.json`, hash: digest(canonicalJson(receipt)) };
  const metadata = { receiptId: id, ruleKey: receipt.ruleKey, receiptHash: receipt.hash, artifactHash: artifact.hash };
  const reasoning = `Without the change its test failed: ${receipt.evidence?.failure}. With the change it passed.`;
  const trace = { seed: id, input: `Share ${id}`, output: text, reasoning };
  const fields = {
    receipt, status, confirmedBy, predecessor: predecessor?.receipt.id ?? null, datapackId,
    mode: memoryId === undefined ? 'promote' : 'unconfirmed report', memoryId, text, metadata, artifact, trace,
  };
  const json = canonicalJson(fields);
  if (json !== canonicalJson(redact(fields))) {
    throw new PolicyError('Possible secret in publication. Check the receipt and destination.');
  }
  return { ...fields, digest: digest(json) };
}

type Reader = (preview: ReturnType<typeof publication>) => Promise<string | undefined>;
type Report = { datapackId: string; memoryId: string };

export async function share(repo: string, id: string, target: Meko | Report, read: Reader) {
  const preview = () => publication(repo, id, target.datapackId, 'memoryId' in target ? target.memoryId : undefined);
  const plan = preview();
  if (plan.status === 'shared') {
    return { id, status: plan.status, confirmedBy: plan.confirmedBy, note: 'Already shared' };
  }
  if (!plan.datapackId?.trim()) {
    throw new InvalidInput('Set MEKO_DATAPACK_ID before confirming');
  }
  if (await read(structuredClone(plan)) !== `${id} ${plan.digest}`) {
    throw new InvalidInput('Publication cancelled or confirmation mismatched');
  }
  const actions: string[] = [];
  function check(action?: string) {
    if (preview().digest !== plan.digest) {
      throw new PolicyError('Publication changed. Review a fresh preview');
    }
    if (action) {
      actions.push(action);
    }
    return true;
  }

  async function promote(meko: Meko) {
    const { receipt, text, artifact, metadata, trace } = plan;
    const find = (promoted: boolean) => meko.findMemory(text, id, receipt.hash, promoted, () => check('conversation_create'));
    // A previous attempt may have succeeded before the reply was lost.
    const existing = await find(true);
    if (existing) {
      return existing.id;
    }
    let memory = await find(false);
    if (!memory) {
      check('artifact_put');
      await meko.putArtifact(artifact.filename, canonicalJson(receipt));
      check('memory_add');
      await meko.addMemory(text, metadata);
      memory = await find(false);
    }
    if (!memory?.id) {
      throw new PolicyError(`Meko does not list ${id} yet`);
    }
    check('conversation_add_message');
    await meko.addTrace(trace.seed, trace.input, trace.output, trace.reasoning);
    check('memory_promote');
    await meko.promote(String(memory.id));
    const promoted = await find(true);
    if (!promoted) {
      throw new PolicyError(`Meko has not confirmed ${id} as shared`);
    }
    return promoted.id;
  }

  check();
  try {
    const manual = 'memoryId' in target;
    const memoryId = manual ? plan.memoryId : await promote(target);
    const confirmedBy = manual ? 'reported' : 'meko';
    const event = { type: 'shared', receiptId: id, memoryId, confirmedBy, at: new Date().toISOString() };
    record(repo, event, check);
    const note = confirmedBy === 'meko' ? 'Confirmed in Meko' : 'Recorded as reported. ProofMemory did not check Meko';
    return { id, status: 'shared', confirmedBy, note };
  } catch (error) {
    if (!actions.length) {
      if (error instanceof MekoUnavailable) {
        throw new MekoUnavailable('Could not connect to Meko for publication');
      }
      throw error;
    }
    const why = error instanceof PolicyError ? error.message : 'Publication interrupted';
    const Failure = error instanceof MekoUnavailable ? MekoUnavailable : PolicyError;
    throw new Failure(`${why}. ${actions.join(', ')} may have occurred. Reconcile Meko and the ledger before retrying.`);
  }
}

type RecallOptions = ContextOptions & { paths?: string[] };

export function checkBytes(maxBytes?: number) {
  if (maxBytes !== undefined && (!Number.isSafeInteger(maxBytes) || maxBytes < 0)) {
    throw new InvalidInput('maxBytes must be a non-negative integer');
  }
}

export function recallOptions(paths: string[] = [], maxBytes?: number, brief = false, maxResponseBytes?: number): RecallOptions {
  if (!Array.isArray(paths) || paths.some(path => typeof path !== 'string' || !path.trim() || path.includes('\0'))) {
    throw new InvalidInput('paths must be a list of file paths');
  }
  checkBytes(maxBytes);
  if (typeof brief !== 'boolean') {
    throw new InvalidInput('brief must be a boolean');
  }
  if (maxResponseBytes !== undefined && (!Number.isSafeInteger(maxResponseBytes) || maxResponseBytes < 0)) {
    throw new InvalidInput('maxResponseBytes must be a non-negative integer');
  }
  return { paths: paths.map(path => normalPath(path.replaceAll('\\', '/'))), maxBytes, brief, maxResponseBytes };
}

type RecallRequest = Omit<RecallOptions, 'limit'> & { query?: string; mekoAnswer?: unknown; ref?: string };

export async function recallDecisions(repo: string, request: RecallRequest) {
  const { query, mekoAnswer, ref = 'HEAD', paths, maxBytes } = request;
  if (typeof ref !== 'string' || !ref.trim() || ref.includes('\0')) {
    throw new InvalidInput('ref must be non-empty text');
  }
  const options = recallOptions(paths, maxBytes, request.brief, request.maxResponseBytes);
  if (request.explain !== undefined && typeof request.explain !== 'boolean') {
    throw new InvalidInput('explain must be a boolean');
  }
  options.explain = request.explain;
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
  return replayAnswer(repo, answer, ref, options, 'meko', query);
}

// Caller-supplied JSON cannot attest to its own origin.
export function recall(repo: string, answer: unknown, ref: string, options: RecallOptions | number = {}) {
  return replayAnswer(repo, answer, ref, typeof options === 'number' ? { limit: options } : options, 'caller');
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function receiptPathsOverlap(raw: unknown, paths: string[], ignoreCase: boolean) {
  if (!Array.isArray(raw)) {
    return false;
  }
  return raw.some(value => {
    if (typeof value !== 'string' || !value.trim() || value.includes('\0')) {
      return false;
    }
    let scope: string;
    try {
      scope = normalPath(value);
    } catch (error) {
      if (error instanceof InvalidInput) {
        return false;
      }
      throw error;
    }
    if (ignoreCase) {
      scope = scope.toLowerCase();
    }
    return paths.some(path => {
      if (scope === '.' && path !== '.') {
        return false;
      }
      const target = ignoreCase ? path.toLowerCase() : path;
      return matchesPath([scope], target) || matchesPath([target], scope);
    });
  });
}

function discoverLocal(known: ReturnType<typeof receipts>, hits: Set<string>, paths: string[], query: string) {
  const terms = new Set((query.match(identifierPattern) ?? []).map(term => term.toLowerCase()));
  const owners = new Map<string, string>();
  const byPath = new Set<string>();
  for (const [id, { status, receipt }] of known) {
    if (status !== 'shared') {
      continue;
    }
    if (paths.length && !hits.has(id) && receiptPathsOverlap(receipt.paths, paths, false)) {
      byPath.add(id);
    }
    if (terms.size === 0) {
      continue;
    }
    const text = [receipt.ruleKey, receipt.claim].filter(value => typeof value === 'string').join(' ');
    for (const token of text.match(identifierPattern) ?? []) {
      const term = token.toLowerCase();
      if (terms.has(term)) {
        // An identifier is rare when it occurs in exactly one shared receipt.
        const owner = owners.get(term);
        owners.set(term, owner === undefined || owner === id ? id : '');
      }
    }
  }
  const byIdentifier = new Set<string>();
  for (const id of owners.values()) {
    if (id && !hits.has(id) && !byPath.has(id)) {
      byIdentifier.add(id);
    }
  }
  return [...[...byPath].sort(), ...[...byIdentifier].sort()].slice(0, maxLocalReplays);
}

async function replayAnswer(repo: string, answer: unknown, ref: string, options: RecallOptions, source: 'meko' | 'caller', query = '') {
  const { paths = [], brief, maxResponseBytes } = options;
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
  const standards: string[] = [];
  let ignored = 0;
  for (const [index, result] of answer.results.entries()) {
    if (!isObject(result) || typeof result.chunk_text !== 'string' || !result.chunk_text.trim()
        || (result.metadata_filters !== undefined && !isObject(result.metadata_filters))
        || (result.document_id != null && typeof result.document_id !== 'string')) {
      throw new InvalidAnswer(`Invalid knowledgebase_search result at index ${index}`);
    }
    // Meko only suggests which receipts matter. The rule text always comes from the ledger.
    // Explained hits must occur in search text. Preserve legacy metadata matching by default.
    const hit = options.explain ? result.chunk_text : JSON.stringify(result);
    const mentioned = hit.match(idPattern) ?? [];
    for (const id of mentioned) {
      ids.add(id);
    }
    const isFile = result.metadata_filters && result.metadata_filters.source !== 'memory' && !result.metadata_filters.memory_id
      && typeof result.document_id === 'string' && result.document_id.trim() !== '';
    if (isFile) {
      standards.push(result.chunk_text);
    } else if (!mentioned.some(id => known.get(id)?.status === 'shared')) {
      ignored++;
    }
  }
  const localReceiptIds = source === 'meko' ? discoverLocal(known, ids, paths, query) : [];
  for (const id of localReceiptIds) {
    ids.add(id);
  }
  const suggested = [...ids].filter(id => known.get(id)?.status === 'shared').map(id => known.get(id)!.receipt);
  const commit = await resolveCommit(repo, ref);
  const runs = await replayAt(repo, commit, suggested);
  // Tests take time. Someone may have revoked or replaced a rule meanwhile.
  const current = receipts(repo);
  const missing = [...ids].filter(id => !current.has(id));
  function check(id: string) {
    const run = runs.get(id);
    if (!run || known.get(id)?.receipt.hash !== current.get(id)?.receipt.hash) {
      return 'untested';
    }
    return { pass: 'passed', fail: 'failed', error: 'unknown' }[run.outcome];
  }
  const events = [];
  if (options.explain) {
    const shared = new Map<string, string>();
    for (const { receipt, status } of current.values()) {
      if (status === 'shared') {
        shared.set(receipt.ruleKey, receipt.id);
      }
    }
    for (const id of ids) {
      const item = current.get(id);
      if (!item) {
        events.push({ id, status: 'missing' });
      } else if (item.status === 'shared') {
        events.push({ id, status: check(id) });
      } else if (item.confirmedBy) {
        const latest = shared.get(item.receipt.ruleKey);
        events.push({
          id, status: item.status, successor: item.successor, current: latest ?? null,
          currentCheck: latest && check(latest),
        });
      }
    }
  }
  const eligible = [];
  const notTrueHere = [];
  const couldNotCheck = [];
  for (const receipt of suggested) {
    const { id, ruleKey } = receipt;
    const status = current.get(id)?.status;
    if (status !== 'shared' || check(id) === 'untested') {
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
      eligible.push(receipt);
    }
  }

  if (paths.length) {
    const matches = (receipt: Receipt) => {
      if (localReceiptIds.length) {
        return receiptPathsOverlap(receipt.paths, paths, false);
      }
      if (!Array.isArray(receipt.paths)) {
        if (source === 'caller') {
          throw new TypeError('Expected a paths array for recall ranking');
        }
        return false;
      }
      const scopes = receipt.paths.filter(path => typeof path === 'string');
      return paths.some(path => matchesPath(scopes, path));
    };
    eligible.sort((a, b) => Number(matches(b)) - Number(matches(a)));
  }

  const rules = eligible.map(receipt => ({ ...describe(receipt), confirmedBy: current.get(receipt.id)!.confirmedBy }));
  const withheld = [...ids].flatMap(id => {
    const item = current.get(id) ?? known.get(id);
    const hidden = options.explain || item?.status === 'superseded' || item?.status === 'revoked' || runs.has(id);
    return hidden && item && !eligible.some(rule => rule.id === id) ? [item.receipt] : [];
  });
  return packRecall({
    ref,
    commit: brief || options.explain || maxResponseBytes !== undefined ? commit : undefined,
    ...(options.explain && { events }),
    source,
    notTrueHere,
    couldNotCheck,
    missingReceiptIds: missing,
    nextSteps: missing.length ? ['Synchronise the trusted ledger for this project and retry recall.'] : [],
    ...(localReceiptIds.length > 0 && { localReceiptIds }),
    ignoredWithoutReceipt: ignored,
  }, rules, standards, withheld, options);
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

function activeProofs(repo: string) {
  return [...receipts(repo).values()].filter(({ status }) => status === 'verified' || status === 'shared');
}

function snapshot(active: ReturnType<typeof activeProofs>) {
  return canonicalJson(active.map(({ receipt }) => [receipt.id, receipt.hash]));
}

function counts() {
  return { expected: 0, attempted: 0, failedAssertions: 0, errors: 0, skipped: 0 };
}

async function strictReview(repo: string, base: string, head: string) {
  const start = performance.now();
  const active = activeProofs(repo);
  const [baseSha, headSha] = await Promise.all([resolveCommit(repo, base), resolveCommit(repo, head)]);
  const list = active.map(item => item.receipt);
  const before = await replayAt(repo, baseSha, list, true);
  const eligible = list.filter(receipt => before.get(receipt.id)!.outcome === 'pass');
  const after = await replayAt(repo, headSha, eligible, true);
  const totals = { active: active.length, eligible: eligible.length, base: counts(), head: counts() };
  const findings = [];
  const notTrueAtBase = [];
  const couldNotCheck = [];
  const coverageReduced = [];
  const incomplete = [];
  for (const { receipt, confirmedBy } of active) {
    const { id, ruleKey } = receipt;
    const prior = before.get(id)!;
    for (const side of ['base', 'head'] as const) {
      const run = side === 'base' ? prior : after.get(id);
      if (!run) {
        continue;
      }
      const count = totals[side];
      count.expected += proofRuns(receipt.flaky);
      if (!run.attempts) {
        count.errors++;
        couldNotCheck.push({ id, side, why: run.detail });
        continue;
      }
      for (const attempt of run.attempts) {
        const { seed, outcome, skipped } = attempt;
        count.attempted++;
        count.skipped += skipped;
        count.failedAssertions += attempt.failedAssertions ?? 0;
        if (outcome === 'error' || skipped) {
          count.errors += Number(outcome === 'error');
          const why = skipped ? 'Proof test skipped cases' : 'Proof test error';
          couldNotCheck.push({ id, side, seed, why });
        }
        if (attempt.failedAssertions) {
          if (side === 'base') {
            notTrueAtBase.push({ id, seed, why: 'Assertion failed' });
          } else {
            findings.push({ id, seed, confirmedBy, problem: 'Assertion failed' });
          }
        }
        if (side === 'head' && outcome === 'pass' && !skipped) {
          const names = prior.attempts![seed - 1]!.passed!;
          const missing = missingCases(names, attempt.passed!);
          if (missing.length) {
            coverageReduced.push({ id, ruleKey, seed, missing });
          }
        }
      }
    }
  }
  if (!eligible.length) {
    incomplete.push('No eligible base proofs');
  }
  for (const [ref, expected, side] of [[base, baseSha, 'Base'], [head, headSha, 'Head']] as const) {
    if (expected !== await resolveCommit(repo, ref).catch(() => undefined)) {
      incomplete.push(`${side} ref changed or became unavailable`);
    }
  }
  try {
    if (snapshot(active) !== snapshot(activeProofs(repo))) {
      incomplete.push('Active proofs changed');
    }
    const ledger = audit(repo);
    if (!ledger.ok || ledger.droppedTail) {
      incomplete.push('Ledger audit incomplete');
    }
  } catch {
    incomplete.push('Ledger unavailable');
  }
  const inconclusive = Boolean(incomplete.length || notTrueAtBase.length || couldNotCheck.length || coverageReduced.length);
  const elapsedMs = Math.round(performance.now() - start);
  return {
    base: baseSha, head: headSha, elapsedMs, checked: after.size, totals, incomplete,
    findings, coverageReduced, notTrueAtBase, couldNotCheck, inconclusive,
  };
}

export async function review(repo: string, base: string, head: string, strict = false) {
  if (strict) {
    return strictReview(repo, base, head);
  }
  const start = performance.now();
  const active = activeProofs(repo);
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
    const event = { type: 'revoked', receiptId: id, reason, at: new Date().toISOString() };
    record(repo, event, () => receiptDetails(repo, id).status !== 'revoked');
  }
  const wasShared = found.status === 'shared' || found.status === 'superseded';
  const note = wasShared
    ? 'Recall no longer returns it. Check for a copy under Collective Memory in the Meko portal and delete it'
    : 'Recorded';
  return { id, status: 'revoked', note };
}
