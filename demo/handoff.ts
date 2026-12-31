// Run with node demo/handoff.ts. Only the temporary shop gets a receipt.
import assert from 'node:assert/strict';
import { copyFileSync } from 'node:fs';
import { join } from 'node:path';
import { submit } from '../src/gate.ts';
import { checkHandoff, createHandoff } from '../src/handoff.ts';
import { git, stagedCommit, withWorktree } from '../src/run.ts';
import { commit, createShop, decide, goodChange } from './fixture.ts';

// Each worker gets the repository and one serialized assignment, no other task context.
export async function worker(repo: string, json: string, sourceRef?: string) {
  const { digest, baseSha, goal, paths, receiptIds } = JSON.parse(json);
  const source = /src\/api\/\w+\.js/.exec(goal)?.[0];
  assert.ok(source, 'The goal must name the handler to copy');
  const [target] = paths;
  const candidateSha = await withWorktree(repo, baseSha, async dir => {
    if (sourceRef) {
      await git(dir, ['restore', '--source', sourceRef, '--', source]);
    }
    copyFileSync(join(dir, source), join(dir, target));
    await git(dir, ['add', '--', target]);
    return stagedCommit(dir, baseSha);
  });
  await git(repo, ['branch', `worker-${digest}`, candidateSha]);
  return { digest, candidateSha, citations: receiptIds, outstanding: [] };
}

export async function prepareHandoff(repo: string, base: string) {
  const receipt = await submit(repo, await decide(repo, base, goodChange));
  assert.equal(receipt.verdict, 'verified', receipt.detail);
  await commit(repo, goodChange, 'Use coded errors');
  const tasks = ['refunds', 'returns'].map(name => ({
    goal: `Add a ${name} handler by copying src/api/orders.js.`,
    paths: [`src/api/${name}.js`],
    acceptanceCriteria: ['Return the ID on success and an error with code and message for a missing ID.'],
    receiptIds: [receipt.id],
  }));
  return { receipt, tasks };
}

if (import.meta.main) {
  const { repo, base, remove } = await createShop();
  try {
    const { tasks } = await prepareHandoff(repo, base);
    const assignments = await createHandoff(repo, tasks);
    const packets = assignments.map(task => JSON.stringify(task));
    const results = await Promise.all(packets.map(packet => worker(repo, packet)));
    const heads = assignments.map(task => `worker-${task.digest}`);
    const report = await checkHandoff(repo, assignments, results, heads);
    assert.equal(report.verdict, 'verified');
    for (const { candidateSha, paths } of report.checks) {
      assert.equal(await git(repo, ['show', `${candidateSha}:${paths[0]}`]), goodChange['src/api/orders.js']);
    }
    const bytes = packets.map(packet => Buffer.byteLength(packet));
    assert.ok(bytes.every(size => size <= 2048));
    console.log(JSON.stringify({ bytes, ...report }, null, 2));
  } finally {
    remove();
  }
}
