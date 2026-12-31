import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { after, before, test } from 'node:test';
import { promisify } from 'node:util';
import { commit, createShop, goodChange, newStyleHandler, oldStyleHandler } from '../demo/fixture.ts';
import { checkHandoff, createHandoff } from '../src/handoff.ts';
import { Meko } from '../src/meko.ts';
import { git } from '../src/run.ts';
import { record } from '../src/store.ts';

const id = 'PM-0000000000000001';
const orders = 'src/api/orders.js';
const refunds = 'src/api/refunds.js';
const proof = 'test/error-envelope.test.js';
const tasks = [refunds, 'src/api/returns.js'].map(path => ({
  goal: `Add ${path}`, paths: [path], acceptanceCriteria: ['Return coded errors'], receiptIds: [id],
}));

let shop: Awaited<ReturnType<typeof createShop>>;
let repo: string;
let base: string;
let move: string;
let assignments: Awaited<ReturnType<typeof createHandoff>>;
let results: { digest: string; candidateSha: string; citations: string[]; outstanding: string[] }[];

before(async () => {
  shop = await createShop();
  repo = shop.repo;
  base = await commit(repo, goodChange, 'Use coded errors');
  record(repo, {
    type: 'receipt', id, ruleKey: 'shop.errors', claim: 'Use coded errors', reason: 'Clients need codes',
    paths: ['src/api'], verdict: 'verified', tests: [{ path: proof, content: goodChange[proof] }],
  });
  record(repo, { type: 'shared', receiptId: id });
  assignments = await createHandoff(repo, tasks);
  results = [];
  for (const [index, { digest, paths, receiptIds }] of assignments.entries()) {
    await git(repo, ['switch', '-qc', `worker-${index}`, base]);
    const candidateSha = await commit(repo, { [paths[0]!]: goodChange[orders]! }, 'Add handler');
    results.push({ digest, candidateSha, citations: receiptIds, outstanding: [] });
  }
  await git(repo, ['switch', '-qc', 'move', base]);
  move = await commit(repo, { [orders]: null, ...newStyleHandler }, 'Move orders into scope');
  await git(repo, ['switch', '-q', 'main']);
});

after(() => shop.remove());

async function cli(...args: string[]) {
  const { stdout } = await promisify(execFile)(process.execPath, [resolve('src/cli.ts'), 'handoff', ...args], { cwd: repo });
  return JSON.parse(stdout);
}

test('one scoped search supplies both assignments, independent CLI processes review the saved JSON offline', async t => {
  const search = t.mock.fn(async () => ({ results: [{ chunk_text: id }] }));
  t.mock.method(Meko, 'fromEnvironment', () => ({ search }));
  const plan = tasks.map(task => ({ ...task, receiptIds: [] }));
  const batch = await createHandoff(repo, plan, 'main', 'shop API');
  assert.equal(search.mock.callCount(), 1);
  assert.deepEqual(batch, assignments);
  for (const assignment of batch) {
    assert.ok(Buffer.byteLength(JSON.stringify(assignment)) <= 2048);
  }

  writeFileSync(join(repo, 'tasks.json'), JSON.stringify(tasks));
  assert.deepEqual(await cli('create', '--file', 'tasks.json'), batch);
  writeFileSync(join(repo, 'assignments.json'), JSON.stringify(batch));
  writeFileSync(join(repo, 'results.json'), JSON.stringify([...results].reverse()));
  const check = () => cli('check', '--file', 'assignments.json', '--results', 'results.json',
    '--head', 'worker-0', '--head', 'worker-1');
  const reports = await Promise.all([check(), check()]);
  for (const report of reports) {
    assert.equal(report.verdict, 'verified');
    assert.deepEqual(report.checks.map(check => check.paths), tasks.map(task => task.paths));
    assert.deepEqual(report.checks.map(check => check.review.checked), [1, 1]);
    assert.ok(report.checks.every(check => !('totals' in check.review)), 'handoff retains normal review');
  }
  assert.equal((await git(repo, ['worktree', 'list'])).trim().split('\n').length, 1);
});

test('canonical digest binds the whole task and overlapping scopes fail at creation and check', async () => {
  const [first, second] = assignments;
  const [worker] = results;
  const same = { receiptIds: [id], paths: ['./' + refunds], goal: first!.goal, acceptanceCriteria: first!.acceptanceCriteria };
  assert.deepEqual(await createHandoff(repo, [same]), [first]);
  const parent = { ...tasks[0], paths: ['src/api'] };
  await assert.rejects(createHandoff(repo, [tasks[0], parent]), /Overlapping/);
  const [wide] = await createHandoff(repo, [parent]);
  await assert.rejects(checkHandoff(repo, [wide, second], results, ['worker-0', 'worker-1']), /Overlapping/);
  await assert.rejects(createHandoff(repo, [{ ...parent, paths: ['src/..'] }]), /Unsafe/);
  await assert.rejects(checkHandoff(repo, [{ ...first, acceptanceCriteria: ['Anything'] }], [worker], ['worker-0']), /digest/);
  await assert.rejects(checkHandoff(repo, [wide], [worker], ['worker-0']), /Missing result/);
});

test('absolute paths cannot normalize to empty assignment scopes', async () => {
  for (const path of ['/', '//', '/src/..']) {
    await assert.rejects(createHandoff(repo, [{ ...tasks[0], paths: [path] }]), /Unsafe/);
  }
});

test('handoff reads Windows UTF-8 JSON and requires a head for each result', async () => {
  const file = 'tâches locales.json';
  const json = JSON.stringify(tasks, null, 2).replaceAll('\n', '\r\n');
  writeFileSync(join(repo, file), '\uFEFF' + json);
  assert.deepEqual(await cli('create', '--file', file), assignments);
  writeFileSync(join(repo, 'plan.json'), JSON.stringify(assignments));
  writeFileSync(join(repo, 'reports.json'), JSON.stringify(results));
  await assert.rejects(cli('check', '--file', 'plan.json', '--results', 'reports.json'), { code: 2 });
});

test('stale base, changed head, fabricated or missing work and bad citations cannot complete', async () => {
  const [first] = assignments;
  const [worker] = results;
  const check = (result: unknown, head = 'worker-0') => checkHandoff(repo, [first], [result], [head]);
  await assert.rejects(checkHandoff(repo, assignments, results, ['worker-0', 'worker-1'], shop.base), /Stale/);
  await assert.rejects(checkHandoff(repo, assignments, [worker], ['worker-0', 'worker-1']), /one result/);
  await assert.rejects(check(worker, 'worker-1'), /Candidate changed/);
  await assert.rejects(check({ ...worker, candidateSha: base }, 'main'), /No changes/);
  await assert.rejects(check({ ...worker, candidateSha: shop.base }, shop.base), /does not descend/);
  await assert.rejects(check({ ...worker, outstanding: ['Fix errors'] }), /Outstanding/);
  await assert.rejects(check({ ...worker, citations: [] }), /Citations/);
  await assert.rejects(check({ ...worker, citations: [id, 'PM-0000000000000002'] }), /Citations/);
  await assert.rejects(check({ ...worker, verdict: 'verified' }), /Unknown field/);
  await assert.rejects(checkHandoff(repo, [first], [{ ...worker, candidateSha: move }], [move], base), /Unexpected path: src\/api\/orders/);
});

test('full review catches a broken rule even when it was not cited', async () => {
  await git(repo, ['switch', '-qc', 'broken', base]);
  const candidateSha = await commit(repo, oldStyleHandler, 'Return string errors');
  const task = { ...tasks[0], receiptIds: [] };
  const batch = await createHandoff(repo, [task], base);
  const worker = { digest: batch[0]!.digest, candidateSha, citations: [], outstanding: [] };
  const report = await checkHandoff(repo, batch, [worker], ['broken'], base);
  assert.equal(report.verdict, 'rejected');
  assert.equal(report.checks[0]!.review.findings[0]!.id, id);
});

test('unknown proofs and lost cases need explicit resolution bound to this candidate', async () => {
  const unknown = 'PM-0000000000000002';
  record(repo, {
    type: 'receipt', id: unknown, ruleKey: 'missing', verdict: 'verified',
    tests: [{ path: 'test/missing.test.js', content: "import './absent.js';" }],
  });
  const batch = await createHandoff(repo, [{ ...tasks[0], paths: ['src/api'] }], base);
  const check = (candidateSha: string, tokens: string[] = []) => {
    const worker = { ...results[0], digest: batch[0]!.digest, candidateSha };
    return checkHandoff(repo, batch, [worker], [candidateSha], base, tokens);
  };
  const partial = await check(results[0]!.candidateSha);
  assert.equal(partial.verdict, 'inconclusive');
  assert.equal(partial.checks[0]!.review.couldNotCheck[0]!.id, unknown);
  assert.equal(partial.checks[0]!.review.checked, 1);
  record(repo, { type: 'revoked', receiptId: unknown });
  const reduced = await check(move);
  assert.equal(reduced.verdict, 'inconclusive');
  assert.equal(reduced.checks[0]!.review.coverageReduced[0]!.id, id);
  const token = reduced.checks[0]!.resolution!;
  assert.equal((await check(move, [token])).verdict, 'verified');
  await git(repo, ['switch', '-q', 'move']);
  const next = await commit(repo, { [refunds]: newStyleHandler[refunds] + '\n' }, 'Revise handler');
  assert.equal((await check(next, [token])).verdict, 'inconclusive');
});

test('revocation invalidates an existing result and zero checked proofs cannot verify completion', async () => {
  record(repo, { type: 'revoked', receiptId: id });
  await assert.rejects(checkHandoff(repo, assignments, results, ['worker-0', 'worker-1'], base), /inactive citation/);
  const batch = await createHandoff(repo, [{ ...tasks[0], receiptIds: [] }], base);
  const worker = { ...results[0], digest: batch[0]!.digest, citations: [] };
  const report = await checkHandoff(repo, batch, [worker], ['worker-0'], base);
  assert.equal(report.verdict, 'inconclusive');
  assert.equal(report.checks[0]!.resolution, undefined);
});
