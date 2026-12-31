// Run with node demo/story.ts. Only disposable shops get branches or ledger entries.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { mock } from 'node:test';
import { createHandoff, type checkHandoff } from '../src/handoff.ts';
import { Meko, MekoUnavailable } from '../src/meko.ts';
import { replay } from '../src/memory.ts';
import { git } from '../src/run.ts';
import { record } from '../src/store.ts';
import { admitEnvelopeUpgrade, commit, createShop } from './fixture.ts';
import { prepareHandoff, worker } from './handoff.ts';
import { measureProof, useFixtureDates } from './proof-upgrade.ts';

function row(...cells: (string | number)[]) {
  console.log(cells.join(' | '));
}

function saved(file: string) {
  return JSON.parse(readFileSync(new URL('../results/' + file, import.meta.url), 'utf8'));
}

function transfers() {
  const { promotedReceipts } = saved('meko/records.json').rejectedClaimCheck;
  for (const file of ['3-claude-uses-codex-rule.json', '4-codex-searches-meko-itself.json']) {
    const session = saved('transfer/' + file);
    const calls: { tool: string; output: string }[] = session.toolCalls;
    const search = calls.find(call => call.tool.endsWith('knowledgebase_search'));
    const recall = calls.find(call => call.tool.endsWith('recall_decisions'));
    assert.equal(session.reachedMekoItself, true);
    assert.ok(search && recall);
    const { rules, notTrueHere } = JSON.parse(recall.output);
    const ids = rules.map((rule: { id: string }) => rule.id);
    assert.deepEqual(ids.toSorted(), promotedReceipts.toSorted());
    for (const id of ids) {
      assert.ok(session.finalMessage.includes(id));
    }
    // HEAD is not a commit hash. The recordings predate omission and unknown counts.
    row(`Hosted transfer ${file[0]} (${session.agent})`, 'saved hosted recording', 'Meko sign-in', '-', '-',
      ids.join(', '), rules.length, '-', `${ids.length} cited, notTrueHere=${notTrueHere.length}`, '-', '-');
  }
}

async function handoff() {
  const { repo, base, remove } = await createShop();
  try {
    const { receipt, tasks } = await prepareHandoff(repo, base);
    record(repo, { type: 'shared', receiptId: receipt.id, confirmedBy: 'reported' });
    const search = mock.fn(async () => ({ results: [{ chunk_text: receipt.id }] }));
    const client = mock.method(Meko, 'fromEnvironment', () => ({ search }));
    const plan = tasks.map(task => ({ ...task, receiptIds: [] }));
    const batch = await createHandoff(repo, plan, 'HEAD', 'shop API');
    client.mock.restore();
    assert.equal(search.mock.callCount(), 1);
    const packets = batch.map(task => JSON.stringify(task));
    writeFileSync(join(repo, 'assignments.json'), JSON.stringify(batch));
    // Both cite the rule and report no outstanding work. Only refunds copies the stale handler.
    const results = [await worker(repo, packets[0]!, base), await worker(repo, packets[1]!)];
    writeFileSync(join(repo, 'workers.json'), JSON.stringify(results));
    const heads = batch.flatMap(task => ['--head', `worker-${task.digest}`]);
    const run = spawnSync(process.execPath, [
      join(import.meta.dirname, '../src/cli.ts'), 'handoff', 'check',
      '--file', 'assignments.json', '--results', 'workers.json', ...heads,
    ], { cwd: repo, encoding: 'utf8', windowsHide: true });
    assert.equal(run.status, 3, run.stderr || run.stdout);
    const { checks }: Awaited<ReturnType<typeof checkHandoff>> = JSON.parse(run.stdout);
    assert.deepEqual(checks.map(check => check.verdict), ['rejected', 'verified']);
    assert.equal(checks[0]!.review.findings[0]?.id, receipt.id);
    assert.match(checks[0]!.review.findings[0]!.problem, /refunds\.js must return/);
    for (const [index, check] of checks.entries()) {
      const { review, receiptIds, candidateSha, verdict } = check;
      assert.deepEqual(receiptIds, [receipt.id]);
      const size = Buffer.byteLength(packets[index]!);
      row(index ? 'Worker, current copy' : 'Worker, stale copy reports done', 'test stand-in', '1 scoped search/batch',
        'simulated person report', candidateSha, receiptIds.join(', '), receiptIds.length,
        review.couldNotCheck.length, `review ${verdict}`, review.elapsedMs, `${size}/2048 assignment`);
    }
  } finally {
    remove();
  }
}

async function proofs() {
  const { repo, remove } = await createShop();
  try {
    const { original, replacement, healthy } = await admitEnvelopeUpgrade(repo);
    assert.equal(replacement.verdict, 'verified', replacement.detail);
    for (const receipt of [original.receipt, replacement]) {
      const start = performance.now();
      const report = await measureProof(repo, receipt.id, healthy);
      const elapsed = Math.round(performance.now() - start);
      const unknown = report.results.filter(result => result.outcome === 'unchecked').length;
      const outcomes = report.results.map(result => result.outcome).join(', ');
      const result = `${report.caught}/${report.results.length} caught (code, message) ${outcomes}`;
      const old = receipt === original.receipt;
      row(old ? 'Old proof' : 'Replacement proof', 'current offline replay', '-',
        old ? original.confirmedBy ?? '-' : 'unshared', healthy, receipt.id, '-', unknown,
        result, elapsed, Buffer.byteLength(JSON.stringify(report)));
    }

    await git(repo, ['switch', '--detach', healthy]);
    const path = 'showcase/src/api/invoices.js';
    const source = readFileSync(join(repo, path), 'utf8');
    const edited = await commit(repo, { [path]: '// Invoice lookup\n' + source }, 'Comment only');
    const start = performance.now();
    const run = (await replay(repo, edited, [replacement])).get(replacement.id)!;
    row('Harmless comment', 'current offline replay', '-', 'unshared', edited, replacement.id, '-',
      Number(run.outcome === 'error'), run.outcome, Math.round(performance.now() - start),
      Buffer.byteLength(JSON.stringify(run)));
  } finally {
    remove();
  }
}

for (const name of ['GIT_DIR', 'GIT_COMMON_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE', 'GIT_OBJECT_DIRECTORY', 'MEKO_API_KEY']) {
  delete process.env[name];
}
assert.throws(() => Meko.fromEnvironment(), MekoUnavailable);
useFixtureDates();
row('Step', 'Evidence label', 'Source of search', 'Source of confirmation', 'Commit', 'Receipt IDs',
  'Eligible rules', 'Omitted or unknown', 'Proof result', 'Elapsed ms', 'Serialized bytes');
transfers();
await handoff();
await proofs();
console.log('The first two promotions were reported. Owner review came later. Citations cannot establish what caused the edits.');
console.log('Live access is unavailable in this no-key run. Stand-ins prove neither hosted API-key access nor plugin use with a real model.');
console.log('The proof comparison covers only these two mutations. The replacement remains local.');
