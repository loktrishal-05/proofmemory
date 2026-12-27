// Sharing, recall and review. All three trust the ledger, and re-run a receipt's own test to see if it still holds.
import { digest, writeTests } from './gate.ts';
import type { Meko } from './meko.ts';
import { resolveCommit, runTests, withWorktree } from './run.ts';
import type { TestRun } from './run.ts';
import { receipts, record } from './store.ts';
import type { Receipt } from './store.ts';
import { canonicalJson } from './vendor/ledger.ts';

const idPattern = /PM-[0-9a-f]{16}/g;

export class PolicyError extends Error {}

function describe({ id, ruleKey, claim, reason, paths, agent }: Receipt) {
  return { id, ruleKey, claim, reason, paths, provenBy: agent };
}

export async function replay(repo: string, ref: string, list: Receipt[]) {
  const results = new Map<string, TestRun>();
  if (list.length === 0) {
    return results;
  }
  const commit = await resolveCommit(repo, ref);
  // Each receipt gets a clean checkout, so one receipt's test files cannot affect another's result.
  for (const receipt of list) {
    const run = await withWorktree(repo, commit, dir => {
      writeTests(dir, receipt.tests);
      return runTests(dir, receipt.tests.map(test => test.path));
    });
    results.set(receipt.id, run);
  }
  return results;
}

export async function share(repo: string, id: string, meko: Meko) {
  const found = receipts(repo).get(id);
  if (!found) {
    throw new PolicyError(`No receipt ${id} in this project`);
  }
  if (found.status === 'shared') {
    return { id, status: 'shared', note: 'Already shared' };
  }
  if (found.status !== 'verified') {
    throw new PolicyError(`${id} is ${found.status}, so it cannot be shared`);
  }
  const { receipt } = found;
  // Look before writing: an earlier try may have reached Meko before its reply was lost.
  if (!await meko.findMemory(id, true)) {
    let memory = await meko.findMemory(id, false);
    if (!memory) {
      const file = canonicalJson(receipt);
      await meko.putArtifact(`${id}.json`, file);
      const text = `[${id}] ${receipt.claim} Reason: ${receipt.reason} Applies to: ${receipt.paths.join(', ')}. `
        + `Rule: ${receipt.ruleKey}. Proven by a test, submitted by ${receipt.agent}.`;
      await meko.addMemory(text, { receiptId: id, ruleKey: receipt.ruleKey, receiptHash: receipt.hash, artifactHash: digest(file) });
      memory = await meko.findMemory(id, false);
    }
    if (!memory?.id) {
      throw new PolicyError(`Meko does not list ${id} yet. Nothing was shared. Run the same command again`);
    }
    await meko.promote(String(memory.id));
    if (!await meko.findMemory(id, true)) {
      throw new PolicyError(`Meko has not confirmed ${id} as shared. Run the same command again`);
    }
  }
  record(repo, { type: 'shared', receiptId: id, at: new Date().toISOString() });
  return { id, status: 'shared', note: 'Confirmed in Meko' };
}

export async function recall(repo: string, query: string, ref: string, meko: Meko, limit = 5) {
  const answer = await meko.search(query, 20);
  const results: unknown[] = Array.isArray(answer.results) ? answer.results : [];
  const known = receipts(repo);
  const ids = new Set<string>();
  let ignored = 0;
  for (const result of results) {
    // Meko only suggests which receipts matter. The rule text always comes from the ledger.
    const mentioned = JSON.stringify(result).match(idPattern) ?? [];
    const shared = mentioned.filter(id => known.get(id)?.status === 'shared');
    shared.forEach(id => ids.add(id));
    if (shared.length === 0) {
      ignored++;
    }
  }
  const list = [...ids].slice(0, limit).map(id => known.get(id)!.receipt);
  const runs = await replay(repo, ref, list);
  const holds = list.filter(receipt => runs.get(receipt.id)!.outcome === 'pass');
  const doesNotHold = list.filter(receipt => runs.get(receipt.id)!.outcome !== 'pass');
  return {
    ref,
    rules: holds.map(describe),
    notTrueHere: doesNotHold.map(receipt => ({ ...describe(receipt), why: runs.get(receipt.id)!.detail })),
    ignoredWithoutReceipt: ignored,
  };
}

export async function review(repo: string, base: string, head: string) {
  const active = [...receipts(repo).values()].filter(({ status }) => status === 'verified' || status === 'shared');
  const list = active.map(({ receipt }) => receipt);
  const before = await replay(repo, base, list);
  const after = await replay(repo, head, list.filter(receipt => before.get(receipt.id)!.outcome === 'pass'));
  const findings = [];
  const notTrueAtBase = [];
  for (const { receipt, status } of active) {
    const run = after.get(receipt.id);
    if (!run) {
      notTrueAtBase.push({ ...describe(receipt), why: before.get(receipt.id)!.detail });
    } else if (run.outcome !== 'pass') {
      findings.push({ ...describe(receipt), sharedInMeko: status === 'shared', problem: run.detail });
    }
  }
  return { base, head, checked: after.size, findings, notTrueAtBase };
}

export function revoke(repo: string, id: string, reason: string) {
  const found = receipts(repo).get(id);
  if (!found) {
    throw new PolicyError(`No receipt ${id} in this project`);
  }
  if (found.status !== 'revoked') {
    record(repo, { type: 'revoked', receiptId: id, reason, at: new Date().toISOString() });
  }
  const wasShared = found.status === 'shared' || found.status === 'superseded';
  const note = wasShared
    ? 'Recall no longer returns it. Meko still has a copy: delete it under Collective Memory in the portal'
    : 'Recorded';
  return { id, status: 'revoked', note };
}
