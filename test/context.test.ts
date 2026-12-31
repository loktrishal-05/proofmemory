import assert from 'node:assert/strict';
import { test } from 'node:test';
import { packRecall, serializeRecall } from '../src/context.ts';
import { InvalidInput } from '../src/gate.ts';

const diagnostics = {
  ref: 'HEAD',
  commit: 'a'.repeat(40),
  source: 'caller' as const,
  notTrueHere: [{ id: 'PM-0000000000000003', ruleKey: 'stale', why: 'Assertion failed' }],
  couldNotCheck: [{ id: 'PM-0000000000000004', ruleKey: 'unknown', why: 'Proof test error' }],
  missingReceiptIds: ['PM-0000000000000005'],
  nextSteps: ['Synchronise the trusted ledger for this project and retry recall.'],
  ignoredWithoutReceipt: 2,
};
const rule = {
  id: 'PM-0000000000000001',
  ruleKey: 'shop.names',
  claim: 'Use "é" and 🧭.\nKeep \\ and \t verbatim.',
  reason: 'Old clients expect this.',
  paths: ['src/日本語', 'test/names.js'],
  provenBy: 'codex',
  confirmedBy: 'reported' as const,
};

function bytes(value: unknown) {
  return Buffer.byteLength(JSON.stringify(value));
}

test('the exact response boundary includes Unicode, JSON escapes, paths and diagnostics', () => {
  const guide = '📚 "a"\n\\'.repeat(12);
  for (const brief of [false, true]) {
    const render = (maxResponseBytes?: number) =>
      packRecall(diagnostics, [rule], [guide], [], { brief, maxResponseBytes });
    const full = render();
    const size = bytes(full);
    assert.equal(serializeRecall(full), JSON.stringify(full));
    assert.deepEqual(render(size), full);
    assert.equal(full.rules[0]!.claim, rule.claim);
    assert.deepEqual(full.rules[0]!.paths, rule.paths);
    assert.deepEqual(full.unverifiedGuidance, [guide]);
    const smaller = render(size - 1);
    assert.ok(bytes(smaller) <= size - 1);
    assert.deepEqual(smaller.rules, full.rules);
    assert.deepEqual(smaller.unverifiedGuidance, []);
    assert.equal(smaller.omittedStandards, 1);
    assert.deepEqual(smaller.omitted, [{ standard: 0, why: 'over the response byte budget' }]);
  }
});

test('explanation and omission bytes are mandatory even when a quoted Unicode claim is dropped', () => {
  const events = [{ id: rule.id, status: 'passed' }];
  const render = (maxResponseBytes?: number) =>
    packRecall({ ...diagnostics, events }, [rule], [rule.claim], [], { maxResponseBytes });
  const full = render();
  assert.deepEqual(render(bytes(full)), full);
  const minimum = render(bytes(full) - 1);
  assert.deepEqual(minimum.events, [{ id: rule.id, status: 'omitted' }]);
  assert.deepEqual(minimum.unverifiedGuidance, []);
  assert.deepEqual(render(bytes(minimum)), minimum);
  assert.throws(() => render(bytes(minimum) - 1), /maxResponseBytes/);
});

test('mandatory diagnostics and omissions must fit, even if the last excerpt is cheaper to keep', () => {
  const render = (maxResponseBytes: number) =>
    packRecall(diagnostics, [rule], ['é'], [], { brief: true, maxResponseBytes });
  const minimum = {
    ...diagnostics,
    rules: [],
    omitted: [{ id: rule.id, why: 'over the response byte budget' }],
    approvedStandards: [],
    unverifiedGuidance: ['é'],
    omittedStandards: 0,
  };
  assert.deepEqual(render(bytes(minimum)), minimum);
  assert.throws(() => render(bytes(minimum) - 1), InvalidInput);
  assert.throws(() => render(0), /maxResponseBytes/);
});

test('a large rule can be skipped for a later rule, but its claim and reason cannot return through guidance', () => {
  const large = { ...rule, paths: ['x'.repeat(2000)] };
  const second = { ...rule, id: 'PM-0000000000000002', claim: 'Keep me', reason: 'Different reason' };
  const answer = packRecall(diagnostics, [large, second], [large.claim, large.reason, 'guide'], [], {
    brief: true, maxResponseBytes: 1100,
  });
  assert.deepEqual(answer.rules.map(item => item.id), [second.id]);
  assert.deepEqual(answer.unverifiedGuidance, ['guide']);
  assert.deepEqual(answer.omitted, [
    { id: large.id, why: 'over the response byte budget' },
    { standard: 0, why: 'quotes a withheld rule' },
    { standard: 1, why: 'quotes a withheld rule' },
  ]);
  assert.ok(bytes(answer) <= 1100);
});

test('brief still charges the original claim and reason budget, independently of JSON size', () => {
  const cost = Buffer.byteLength(rule.claim + rule.reason);
  const render = (maxBytes: number) =>
    packRecall(diagnostics, [rule], [], [], { brief: true, maxBytes, maxResponseBytes: 1000 });
  assert.equal(render(cost).rules.length, 1);
  assert.deepEqual(render(cost - 1).omitted, [{ id: rule.id, why: 'over the byte budget' }]);
});
