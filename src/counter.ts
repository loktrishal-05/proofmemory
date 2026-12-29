import { mkdirSync, unlinkSync } from 'node:fs';
import { resolve } from 'node:path';
import { InvalidInput, isProtected, stagedChanges } from './gate.ts';
import { runProof } from './memory.ts';
import { git, mapLimit, resolveCommit, withWorktree } from './run.ts';
import { receipts } from './store.ts';
import type { Receipt } from './store.ts';
import { safePath } from './vendor/safe-path.ts';

async function applyCounterexample(dir: string, patch: string, receipt: Receipt) {
  // Stage only. Keep even the new Git blobs in the disposable worktree's temporary directory.
  const objects = `${dir}.objects`;
  mkdirSync(objects);
  const env = {
    ...process.env,
    GIT_OBJECT_DIRECTORY: objects,
    GIT_ALTERNATE_OBJECT_DIRECTORIES: (await git(dir, ['rev-parse', '--path-format=absolute', '--git-path', 'objects'])).trim(),
  };
  try {
    await git(dir, ['apply', '--cached', '--whitespace=nowarn', '--', resolve(patch)], env);
  } catch {
    return 'The patch could not be read or does not apply';
  }
  const changes = await stagedChanges(dir, env);
  if (!changes.length) {
    return 'The patch makes no changes';
  }
  for (const { path, mode, oldMode } of changes) {
    if (![mode, oldMode].every(value => ['000000', '100644', '100755'].includes(value))
        || isProtected(path) || /[\\:]|[. ](?:\/|$)/.test(path)) {
      return 'The patch touches an unsafe or protected path';
    }
    safePath(dir, path);
    if (receipt.tests.some(test => test.path.toLowerCase() === path.toLowerCase())) {
      return 'The patch changes the proof test';
    }
  }
  const files = [];
  for (const { path, status } of changes) {
    if (status === 'D') {
      unlinkSync(safePath(dir, path));
    } else {
      files.push(path);
    }
  }
  if (files.length) {
    await git(dir, ['checkout-index', '--force', '--', ...files], env);
  }
}

export async function counter(repo: string, id: string, patches: string[], ref: string) {
  const found = receipts(repo).get(id);
  if (!found || (found.status !== 'verified' && found.status !== 'shared') || !found.receipt.tests?.length) {
    throw new InvalidInput(`Expected a verified or shared receipt with a proof test: ${id}`);
  }
  const { receipt } = found;
  const commit = await resolveCommit(repo, ref);
  const baseline = await withWorktree(repo, commit, dir => runProof(dir, receipt)).catch(() => undefined);
  const results = await mapLimit(patches, async patch => {
    if (baseline?.outcome !== 'pass') {
      return { patch, outcome: 'unchecked', why: `Unpatched proof did not pass: ${baseline?.detail || 'could not run'}` };
    }
    try {
      return await withWorktree(repo, commit, async dir => {
        const why = await applyCounterexample(dir, patch, receipt);
        if (why) {
          return { patch, outcome: 'unchecked', why };
        }
        const run = await runProof(dir, receipt, 'counter');
        const outcome = { pass: 'survived', fail: 'caught', error: 'unchecked' }[run.outcome];
        return { patch, outcome, why: run.detail || 'The proof test passed' };
      });
    } catch {
      return { patch, outcome: 'unchecked', why: 'Could not safely check out the patch or run the proof test' };
    }
  });
  return { id, ref, results, note: 'Caught patches do not prove the whole claim.' };
}
