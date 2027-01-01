import { digest, InvalidInput, isProtected, matchesPath, normalPath } from './gate.ts';
import { PolicyError, recallDecisions, receiptPathsOverlap, review } from './memory.ts';
import { git, resolveCommit } from './run.ts';
import { receipts } from './store.ts';
import { canonicalJson } from './vendor/ledger.ts';

type Task = {
  goal: string;
  baseSha: string;
  paths: string[];
  acceptanceCriteria: string[];
  receiptIds: string[];
};

function batch(input: unknown, fields: string[]): Record<string, unknown>[] {
  if (!Array.isArray(input) || !input.length) {
    throw new InvalidInput('Expected a non-empty JSON array');
  }
  for (const item of input) {
    if (!item || typeof item !== 'object' || Array.isArray(item)) {
      throw new InvalidInput('Expected a JSON object for each worker');
    }
    for (const key of Object.keys(item)) {
      if (!fields.includes(key)) {
        throw new InvalidInput(`Unknown field: ${key}`);
      }
    }
  }
  return input;
}

function text(value: unknown): value is string {
  return typeof value === 'string' && !!value.trim() && !value.includes('\0');
}

function list(value: unknown, field: string, allowEmpty = false): string[] {
  if (!Array.isArray(value) || !value.every(text) || (!allowEmpty && !value.length)) {
    throw new InvalidInput(`Expected a list of strings for ${field}`);
  }
  return value;
}

function scope(input: unknown, baseSha: string, checking: boolean) {
  const fields = ['goal', 'paths', 'acceptanceCriteria', 'receiptIds', 'baseSha'];
  if (checking) {
    fields.push('digest');
  }
  const assigned: string[] = [];
  return batch(input, fields).map(item => {
    const { goal } = item;
    if (!text(goal)) {
      throw new InvalidInput('A goal is required');
    }
    if ((checking || item.baseSha !== undefined) && item.baseSha !== baseSha) {
      throw new PolicyError('Stale assignment base');
    }
    const paths = list(item.paths, 'paths').map(path => {
      const clean = normalPath(path);
      if (path.split('/').includes('..') || isProtected(clean) || /[. ](\/|$)/.test(clean)) {
        throw new InvalidInput(`Unsafe assignment path: ${path}`);
      }
      const key = clean.toLowerCase();
      if (assigned.some(other => matchesPath([key], other) || matchesPath([other], key))) {
        throw new PolicyError(`Overlapping assignment paths: ${clean}`);
      }
      assigned.push(key);
      return clean;
    }).sort();
    const acceptanceCriteria = list(item.acceptanceCriteria, 'acceptanceCriteria');
    const receiptIds = list(item.receiptIds, 'receiptIds', true);
    return { task: { goal, baseSha, paths, acceptanceCriteria, receiptIds }, digest: item.digest };
  });
}

function seal(task: Task, suggested: string[] = []) {
  const receiptIds = [...new Set([...task.receiptIds, ...suggested])].sort();
  const assignment = { ...task, receiptIds };
  return { ...assignment, digest: digest(canonicalJson(assignment)) };
}

type Assignment = ReturnType<typeof seal>;

function activeProofs(repo: string, assignments: Assignment[]) {
  const active = new Map<string, string>();
  for (const [id, { receipt, status }] of receipts(repo)) {
    if (status === 'verified' || status === 'shared') {
      active.set(id, receipt.hash);
    }
  }
  for (const { receiptIds } of assignments) {
    for (const id of receiptIds) {
      if (!/^PM-[0-9a-f]{16}$/.test(id) || !active.has(id)) {
        throw new PolicyError(`Invalid or inactive citation: ${id}`);
      }
    }
  }
  return canonicalJson([...active]);
}

export async function createHandoff(repo: string, input: unknown, base = 'HEAD', query?: string) {
  const baseSha = await resolveCommit(repo, base);
  const tasks = scope(input, baseSha, false);
  let rules: { id: string; paths: unknown }[] = [];
  if (query !== undefined) {
    // One search and one base replay for the entire batch. Workers only need their assignment.
    const paths = tasks.flatMap(({ task }) => task.paths);
    const answer = await recallDecisions(repo, { query, ref: baseSha, brief: true, paths });
    if (answer.missingReceiptIds.length || answer.couldNotCheck.length) {
      throw new PolicyError(`Resolve recall before assigning work: ${JSON.stringify({
        missingReceiptIds: answer.missingReceiptIds, couldNotCheck: answer.couldNotCheck, nextSteps: answer.nextSteps,
      })}`);
    }
    rules = answer.rules;
  }
  const assignments = tasks.map(({ task }) => {
    const suggested = rules.filter(({ paths }) => Array.isArray(paths)
      && (paths.length === 0 || receiptPathsOverlap(paths, task.paths, true)));
    return seal(task, suggested.map(rule => rule.id));
  });
  activeProofs(repo, assignments);
  return assignments;
}

async function changedPaths(repo: string, assignment: Assignment, head: string) {
  const { baseSha, paths } = assignment;
  try {
    await git(repo, ['merge-base', '--is-ancestor', baseSha, head]);
  } catch (error) {
    if ((error as { code?: number }).code !== 1) {
      throw error;
    }
    throw new PolicyError('Candidate does not descend from the assignment base');
  }
  // Account for both sides of moves, including a deletion outside the assigned folder.
  const diff = await git(repo, ['diff', '--name-only', '-z', '--no-renames', '--ignore-submodules=none', baseSha, head, '--']);
  const changed = diff.split('\0').filter(Boolean);
  if (!changed.length) {
    throw new PolicyError(`No changes for ${assignment.goal}`);
  }
  for (const path of changed) {
    if (isProtected(path) || !matchesPath(paths, normalPath(path))) {
      throw new PolicyError(`Unexpected path: ${path}`);
    }
  }
  return changed;
}

export async function checkHandoff(
  repo: string, input: unknown, results: unknown, heads: string[], base = 'HEAD', resolutions: string[] = [],
) {
  const baseSha = await resolveCommit(repo, base);
  const assignments = scope(input, baseSha, true).map(({ task, digest }) => {
    const assignment = seal(task);
    if (assignment.digest !== digest) {
      throw new PolicyError('Assignment digest mismatch');
    }
    return assignment;
  });
  const workers = batch(results, ['digest', 'candidateSha', 'citations', 'outstanding']);
  if (workers.length !== assignments.length || heads.length !== assignments.length) {
    throw new InvalidInput('Supply one result and one current head per assignment');
  }
  const proofs = activeProofs(repo, assignments);
  const candidates = [];
  for (const [index, assignment] of assignments.entries()) {
    const { digest, receiptIds } = assignment;
    const worker = workers.find(result => result.digest === digest);
    if (!worker) {
      throw new PolicyError(`Missing result for ${digest}`);
    }
    if (list(worker.outstanding, 'outstanding', true).length) {
      throw new PolicyError(`Outstanding work for ${digest}`);
    }
    const citations = list(worker.citations, 'citations', true).toSorted();
    if (canonicalJson(citations) !== canonicalJson(receiptIds)) {
      throw new PolicyError(`Citations do not match assignment ${digest}`);
    }
    const candidateSha = await resolveCommit(repo, heads[index]!);
    if (worker.candidateSha !== candidateSha) {
      throw new PolicyError(`Candidate changed for ${digest}`);
    }
    const paths = await changedPaths(repo, assignment, candidateSha);
    candidates.push({ digest, candidateSha, paths, receiptIds });
  }

  const checks = [];
  for (const candidate of candidates) {
    const report = await review(repo, baseSha, candidate.candidateSha);
    const { findings, checked, couldNotCheck, coverageReduced, notTrueAtBase } = report;
    const cited = ({ id }: { id: string }) => candidate.receiptIds.includes(id);
    const rejected = findings.length > 0 || notTrueAtBase.some(cited);
    const incomplete = !checked || couldNotCheck.some(cited);
    // Only the orchestrator can acknowledge specific warnings on this exact revision.
    const resolution = !rejected && !incomplete && (couldNotCheck.length || coverageReduced.length)
      ? digest(canonicalJson({ candidate, couldNotCheck, coverageReduced })) : undefined;
    const pending = incomplete || (resolution !== undefined && !resolutions.includes(resolution));
    const verdict = rejected ? 'rejected' : pending ? 'inconclusive' : 'verified';
    checks.push({ ...candidate, verdict, resolution, review: report });
  }

  if (proofs !== activeProofs(repo, assignments) || baseSha !== await resolveCommit(repo, base)) {
    throw new PolicyError('Proofs or base changed during review');
  }
  for (const [index, check] of checks.entries()) {
    if (check.candidateSha !== await resolveCommit(repo, heads[index]!)) {
      throw new PolicyError('Candidate changed during review');
    }
  }
  const verdict = checks.some(check => check.verdict === 'rejected') ? 'rejected'
    : checks.some(check => check.verdict === 'inconclusive') ? 'inconclusive' : 'verified';
  return { verdict, checks };
}
