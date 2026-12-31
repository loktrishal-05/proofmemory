import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { after, before, test } from 'node:test';
import { commit, createShop } from '../demo/fixture.ts';
import { proofUpgrade } from '../demo/proof-upgrade.ts';
import { review } from '../src/memory.ts';
import { git } from '../src/run.ts';
import { ledgerPath, record } from '../src/store.ts';

const id = 'PM-0123456789abcdef';
const proof = 'test/proof.test.js';
const cli = resolve('src/cli.ts');
let shop: Awaited<ReturnType<typeof createShop>>;

before(async () => {
  shop = await createShop();
  const { repo } = shop;
  const content = `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
const value = readFileSync('value', 'utf8').trim();
test('check', t => {
  if (value === 'skip') {
    return t.skip();
  }
  if (value === 'error') {
    throw new Error('cannot check');
  }
  if (process.env.FLAKE_SEED === '37' || value === 'bad-early') {
    assert.ok(!value.startsWith('bad'));
  }
});
const skip = value.startsWith('bad-') && process.env.FLAKE_SEED === '37';
test('another case', { skip }, () => {});
`;
  record(repo, {
    type: 'receipt', id, verdict: 'verified', tests: [{ path: proof, content }],
    flaky: true, evidence: { withChange: [{ seed: 1 }, { seed: 37 }] },
  });
  await commit(repo, { value: 'bad\n' }, 'Fail the saved test');
  await commit(repo, { value: 'good\n', [proof]: 'throw new Error();\n' }, 'Pass only the saved test');
  for (const value of ['bad', 'other', 'skip', 'bad-skip', 'bad-early', 'error']) {
    writeFileSync(join(repo, value), `--- a/value\n+++ b/value\n@@ -1 +1 @@\n-good\n+${value}\n`);
  }
});

after(() => shop.remove());

function run(code: number, patches: string[], ...args: string[]) {
  const files = patches.flatMap(file => ['--patch', file]);
  const result = spawnSync(process.execPath, [cli, 'counter', id, ...files, ...args], {
    cwd: shop.repo, encoding: 'utf8', env: { ...process.env, GIT_INDEX_FILE: join(shop.repo, '.git', 'index') },
  });
  assert.equal(result.status, code, result.stderr + result.stdout);
  return JSON.parse(result.stdout);
}

test('counter requires a proven receipt and at least one patch', () => {
  const { repo } = shop;
  record(repo, { type: 'receipt', id: 'rejected', verdict: 'rejected', tests: [] });
  for (const args of [[id], ['missing', '--patch', 'bad'], ['rejected', '--patch', 'bad']]) {
    const result = spawnSync(process.execPath, [cli, 'counter', ...args], { cwd: repo, encoding: 'utf8' });
    assert.equal(result.status, 2, result.stderr);
  }
});

test('counter uses the saved test and recorded seeds, with a clean checkout per patch', async () => {
  const { repo } = shop;
  const files = [join(repo, 'value'), join(repo, '.git', 'index'), ledgerPath(repo), join(repo, proof)];
  writeFileSync(files[0]!, 'staged');
  await git(repo, ['add', 'value']);
  writeFileSync(files[0]!, 'unstaged');
  const before = files.map(file => readFileSync(file));
  const patches = ['bad', 'missing', 'other'];
  const report = run(3, patches);
  assert.equal(report.id, id);
  assert.equal(report.ref, 'HEAD');
  assert.match(report.note, /caught patches do not prove the whole claim/i);
  assert.deepEqual(report.results.map(result => result.patch), patches);
  assert.deepEqual(report.results.map(result => result.outcome), ['caught', 'unchecked', 'survived']);
  assert.deepEqual(files.map(file => readFileSync(file)), before);
  assert.equal((await git(repo, ['worktree', 'list'])).trim().split('\n').length, 1);
});

test('strict review rejects the partial seed fixture that counter still exercises', async () => {
  const result = await review(shop.repo, 'HEAD', 'HEAD', true);
  assert.equal(result.inconclusive, true);
  assert.equal(result.checked, 0);
  assert.match(result.couldNotCheck[0]!.why, /evidence/);
});

test('counter exits zero only when every patch is caught', () => {
  const report = run(0, ['bad', 'bad']);
  assert.deepEqual(report.results.map(result => result.outcome), ['caught', 'caught']);
});

test('counter accepts a CRLF copy of a patch without rewriting it', () => {
  const name = 'régression 1.patch';
  const file = join(shop.repo, name);
  const patch = readFileSync(join(shop.repo, 'bad'), 'utf8').replaceAll('\n', '\r\n');
  writeFileSync(file, patch);
  assert.equal(run(0, [name]).results[0].outcome, 'caught');
  assert.equal(readFileSync(file, 'utf8'), patch);
});

test('the upgraded envelope proof catches both invoice mutations', async () => {
  const { original, replacement, mutations } = await proofUpgrade();
  assert.equal(mutations, 2);
  assert.equal(original.id, 'PM-573ada7cc5c867e5');
  assert.equal(original.caught, 1);
  assert.equal(replacement.caught, 2);
  assert.deepEqual(original.results.map(({ patch, outcome }) => [patch, outcome]), [
    ['remove-code.patch', 'caught'],
    ['remove-message.patch', 'survived'],
  ]);
  assert.deepEqual(replacement.results.map(({ patch, outcome }) => [patch, outcome]), [
    ['remove-code.patch', 'caught'],
    ['remove-message.patch', 'caught'],
  ]);
});

test('counter leaves every patch unchecked when the unpatched proof fails at the requested ref', () => {
  const report = run(5, ['bad', 'other'], '--ref', 'HEAD^');
  assert.equal(report.ref, 'HEAD^');
  assert.deepEqual(report.results.map(result => result.outcome), ['unchecked', 'unchecked']);
  assert.match(report.results[0].why, /unpatched/i);
});

test('errors, skipped cases and non-applying patches are unchecked even alongside a caught patch', () => {
  writeFileSync(join(shop.repo, 'stale'), '--- a/value\n+++ b/value\n@@ -1 +1 @@\n-old\n+bad\n');
  const report = run(5, ['error', 'skip', 'bad-skip', 'stale', 'bad']);
  assert.deepEqual(report.results.map(result => result.outcome), ['unchecked', 'unchecked', 'unchecked', 'unchecked', 'caught']);
  assert.match(report.results[0].why, /cannot check/);
  assert.match(report.results[1].why, /skip/);
  assert.match(report.results[3].why, /does not apply/);
});

test('a later skipped seed makes an earlier assertion failure unchecked', () => {
  const report = run(5, ['bad-early']);
  assert.equal(report.results[0].outcome, 'unchecked');
  assert.match(report.results[0].why, /skip/);
});

test('counter rejects proof replacement, protected paths, traversal and links', () => {
  const { repo } = shop;
  const patches = [
    `--- a/${proof}\n+++ b/${proof}\n@@ -1 +1 @@\n-throw new Error();\n+assert.fail();\n`,
    ...['.proofmemory/ledger.jsonl', '../escape', 'link'].map(path =>
      `diff --git a/${path} b/${path}
new file mode ${path === 'link' ? '120000' : '100644'}
--- /dev/null
+++ b/${path}
@@ -0,0 +1 @@
+../../outside
\\ No newline at end of file
`),
  ];
  const files = patches.map((patch, index) => {
    const file = `unsafe-${index}.patch`;
    writeFileSync(join(repo, file), patch);
    return file;
  });
  const report = run(5, files);
  assert.deepEqual(report.results.map(result => result.outcome), files.map(() => 'unchecked'));
  assert.match(report.results[0].why, /proof test/);
});
