import assert from 'node:assert/strict';
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { after, before, test } from 'node:test';
import { admitEnvelopeUpgrade, badChanges, commit, createShop, decide, goodChange } from '../demo/fixture.ts';
import { InvalidInput, replaySeeds, submit } from '../src/gate.ts';
import { git, readTap, runTests } from '../src/run.ts';
import { audit, receipts, record } from '../src/store.ts';

let shop: Awaited<ReturnType<typeof createShop>>;

before(async () => {
  shop = await createShop();
});

after(() => shop.remove());

test('verifies a change its test needs, once', async () => {
  const decision = await decide(shop.repo, shop.base, goodChange);
  const receipt = await submit(shop.repo, decision);
  assert.equal(receipt.verdict, 'verified', receipt.detail);
  assert.deepEqual(replaySeeds(receipt), [{ seed: 1 }]);
  assert.deepEqual(replaySeeds(receipt, true).map(run => run.seed), [1, 2, 3]);
  const evidence = { ...receipt.evidence, withChange: [{ seed: 1, outcome: 'pass' }, { seed: 3, outcome: 'pass' }] };
  assert.deepEqual(replaySeeds({ ...receipt, evidence }, true), []);
  assert.match(String(receipt.evidence!.failure), /orders\.js must return/);
  assert.equal(receipt.tests[0]!.content, goodChange['test/error-envelope.test.js']);
  const again = await submit(shop.repo, decision);
  assert.equal(again.hash, receipt.hash);
  assert.equal((await git(shop.repo, ['status', '--porcelain', '--', 'src', 'test'])).trim(), '');
  assert.equal((await git(shop.repo, ['worktree', 'list'])).trim().split('\n').length, 1);
});

const reasons: Record<string, RegExp> = {
  'a test that passes without the change': /passes without the change/,
  'a weakened existing test': /removes assertions/,
  'a deleted test': /is deleted/,
  'a skipped test': /disables or isolates/,
  'a change that breaks another test': /breaks test\/orders/,
  'no test at all': /no test/,
  'a file outside the declared paths': /outside the declared paths/,
};

test('simultaneous submissions return the same receipt and keep the ledger valid', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const decision = await decide(repo, base, goodChange);
  const [first, second] = await Promise.all([submit(repo, decision), submit(repo, decision)]);
  assert.equal(first.verdict, 'verified');
  assert.equal(second.hash, first.hash);
  assert.equal(audit(repo).ok, true);
});

test('a patch converted to CRLF applies without changing the proof source', async () => {
  const decision = await decide(shop.repo, shop.base, goodChange, { ruleKey: 'api.windows' });
  const patch = decision.patch.replaceAll('\n', '\r\n');
  const receipt = await submit(shop.repo, { ...decision, patch });
  assert.equal(receipt.verdict, 'verified', receipt.detail);
  assert.equal(receipt.tests[0].content, goodChange['test/error-envelope.test.js']);
});

for (const [name, files] of Object.entries(badChanges)) {
  test(`rejects ${name}`, async () => {
    const receipt = await submit(shop.repo, await decide(shop.repo, shop.base, files));
    assert.equal(receipt.verdict, 'rejected');
    assert.match(receipt.detail, reasons[name]!);
    assert.deepEqual(receipt.tests, []);
  });
}

test('dash-prefixed test paths are literal to Node and rejected by the gate', async () => {
  const name = '--test-name-pattern=x.test.js';
  const source = "import { test } from 'node:test';\ntest('literal', () => {});\n";
  for (const path of [name, 'test/-nested/example.test.js']) {
    const decision = await decide(shop.repo, shop.base, { ...goodChange, [path]: source });
    const receipt = await submit(shop.repo, decision);
    assert.equal(receipt.verdict, 'rejected');
    assert.match(receipt.detail, /dash/);
  }
  writeFileSync(join(shop.repo, name), source);
  const run = await runTests(shop.repo, [name]);
  assert.equal(run.outcome, 'pass', run.detail);
  assert.equal(run.skipped, 0);
  assert.equal(run.tests, 1);
});

test('a missing import is inconclusive, not proof', async () => {
  const files = {
    'src/api/tax.js': 'export const rate = 1;\n',
    'test/tax.test.js': `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { rate } from '../src/api/tax.js';
test('rate', () => assert.equal(rate, 1));
`,
  };
  const decision = await decide(shop.repo, shop.base, files);
  const receipt = await submit(shop.repo, decision);
  assert.equal(receipt.verdict, 'inconclusive', receipt.detail);
  const retry = await submit(shop.repo, decision);
  assert.ok(retry.seq > receipt.seq);
  record(shop.repo, { type: 'revoked', receiptId: receipt.id });
  assert.equal((await submit(shop.repo, decision)).hash, retry.hash);
  assert.equal(audit(shop.repo).ok, true);
});

test('a verified proof for the missing message leaves the shared envelope rule unchanged', async t => {
  const { repo, remove } = await createShop();
  t.after(remove);
  const { original, replacement } = await admitEnvelopeUpgrade(repo);
  assert.equal(original.status, 'shared');
  assert.equal(replacement.ruleKey, original.receipt.ruleKey);
  assert.equal(replacement.verdict, 'verified', replacement.detail);
  assert.match(String(replacement.evidence!.failure), /invoices\.js must return a string error\.message/);
  assert.deepEqual(replacement.evidence!.replacement, {
    old: { id: original.receipt.id, base: 'pass', changed: 'pass' },
    new: { id: replacement.id, base: 'fail', changed: 'pass' },
  });
  const current = receipts(repo);
  assert.deepEqual(current.get(original.receipt.id), original);
  assert.equal(current.get(replacement.id)!.status, 'verified');
});

test('errors and skips in a previous verified proof do not block a replacement', async t => {
  const { repo, base, remove } = await createShop();
  t.after(remove);
  const decision = await decide(repo, base, goodChange);
  const content = `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/orders.js';
test('old proof', t => {
  if (typeof handler().body.error === 'string') {
    return t.skip();
  }
  if (process.env.FLAKE_SEED === '1') {
    assert.fail('first seed failed');
  }
  throw new Error('cannot check');
});`;
  record(repo, {
    type: 'receipt', id: 'old', ruleKey: decision.ruleKey, verdict: 'verified', flaky: true,
    evidence: { withChange: [{ seed: 1 }, { seed: 37 }] },
    tests: [{ path: 'test/error-envelope.test.js', content }],
  });
  record(repo, { type: 'receipt', id: 'withdrawn', ruleKey: decision.ruleKey, verdict: 'verified' });
  record(repo, { type: 'revoked', receiptId: 'withdrawn' });
  const receipt = await submit(repo, decision);
  assert.equal(receipt.verdict, 'verified', receipt.detail);
  assert.deepEqual(receipt.evidence!.replacement, {
    old: { id: 'old', base: 'error', changed: 'error' },
    new: { id: receipt.id, base: 'fail', changed: 'pass' },
  });
});

const seeded = {
  'src/api/seed.js': 'export const fixed = true;\n',
  'test/seed.test.js': `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync } from 'node:fs';
test('order does not matter', () => {
  const fixed = existsSync(new URL('../src/api/seed.js', import.meta.url));
  assert.ok(fixed || Number(process.env.FLAKE_SEED) % 2 === 0);
});
`,
};

test('a flaky failure needs flaky: true and gets 20 recorded seeds', async () => {
  const plain = await submit(shop.repo, await decide(shop.repo, shop.base, seeded));
  assert.equal(plain.verdict, 'rejected');
  assert.match(plain.detail, /flaky without the change/);
  const receipt = await submit(shop.repo, await decide(shop.repo, shop.base, seeded, { flaky: true }));
  assert.equal(receipt.verdict, 'verified', receipt.detail);
  const evidence = receipt.evidence as { withoutChange: { outcome: string }[]; withChange: unknown[] };
  assert.equal(evidence.withChange.length, 20);
  assert.deepEqual(replaySeeds(receipt, true), evidence.withChange);
  assert.deepEqual(replaySeeds(receipt), evidence.withChange);
  assert.equal(evidence.withoutChange.filter(run => run.outcome === 'fail').length, 10);
});

test('refuses secrets, unknown fields and unsafe paths before running anything', async () => {
  const good = await decide(shop.repo, shop.base, goodChange);
  const records = audit(shop.repo).records.length;
  const fakeKey = `ghp_${'a1B2'.repeat(9)}`;
  const bad = [
    { ...good, reason: `Use ${fakeKey}` },
    { ...good, patch: `${good.patch}\n+const x = '${fakeKey}';\n` },
    { ...good, command: 'rm -rf .' },
    { ...good, paths: ['../other'] },
    { ...good, baseSha: 'HEAD' },
    { ...good, baseSha: 'f'.repeat(40) },
    { ...good, claim: '' },
  ];
  for (const decision of bad) {
    await assert.rejects(submit(shop.repo, decision), InvalidInput);
  }
  assert.equal(audit(shop.repo).records.length, records);
});

test('rejects links, escaping patches and protected files', async () => {
  const good = await decide(shop.repo, shop.base, goodChange);
  const added = (path: string, mode: string) => `diff --git a/${path} b/${path}
new file mode ${mode}
--- /dev/null
+++ b/${path}
@@ -0,0 +1 @@
+../../outside
\\ No newline at end of file
`;
  const cases: [string, RegExp][] = [
    [good.patch + added('src/api/link.js', '120000'), /is a link/],
    [good.patch + added('../escape.js', '100644'), /does not apply/],
    [good.patch + added('.proofmemory/ledger.jsonl', '100644'), /is protected/],
  ];
  for (const [patch, reason] of cases) {
    const receipt = await submit(shop.repo, { ...good, patch, paths: ['.'] });
    assert.equal(receipt.verdict, 'rejected');
    assert.match(receipt.detail, reason);
  }
});

test('records which project tests were already failing', async () => {
  const other = await createShop();
  try {
    const broken = `import { test } from 'node:test';
import assert from 'node:assert/strict';
test('broken', () => assert.ok(false));
`;
    const base = await commit(other.repo, { 'test/broken.test.js': broken }, 'Add a failing test');
    const receipt = await submit(other.repo, await decide(other.repo, base, goodChange));
    assert.equal(receipt.verdict, 'verified', receipt.detail);
    assert.deepEqual(receipt.evidence!.alreadyFailing, ['test/broken.test.js']);
  } finally {
    other.remove();
  }
});

test('a deepEqual failure keeps the multiline diff in the detail', async () => {
  const source = `import { test } from 'node:test';
import assert from 'node:assert/strict';
test('colors', () => assert.deepEqual({ color: 'red' }, { color: 'blue' }));
`;
  writeFileSync(join(shop.repo, 'colors.test.js'), source);
  const run = await runTests(shop.repo, ['colors.test.js']);
  assert.equal(run.outcome, 'fail');
  assert.match(run.detail, /deep-equal: .*'red' .*'blue' \}$/);
  // The assertion message may hold a line separator, which `.` does not match.
  writeFileSync(join(shop.repo, 'separator.test.js'), `import { test } from 'node:test';
import assert from 'node:assert/strict';
test('separator', () => assert.equal('a', 'b', '\\u2028'));
`);
  assert.match((await runTests(shop.repo, ['separator.test.js'])).detail, /'a' !== 'b'/);
});

test('a run without a summary or without tests is an error', () => {
  assert.equal(readTap('').outcome, 'error');
  assert.equal(readTap('# tests 0\n# pass 0\n# fail 0\n# cancelled 0\n# skipped 0\n# todo 0\n').outcome, 'error');
});
