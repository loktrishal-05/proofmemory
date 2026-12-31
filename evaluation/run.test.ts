import assert from 'node:assert/strict';
import { test } from 'node:test';
import { classify } from './run.ts';

test('only confirmed assertion failures count, even with review exit 3', () => {
  const pass = { outcome: 'pass', tests: 1, skipped: 0, detail: '' } as const;
  const fail = { ...pass, outcome: 'fail' } as const;
  const error = { ...pass, outcome: 'error', detail: 'Timed out' } as const;
  assert.equal(classify(0, [pass]), 'pass');
  assert.equal(classify(1, [fail]), 'blocked-by-assertion');
  assert.equal(classify(3, [fail], 3), 'blocked-by-assertion');
  assert.equal(classify(3, [error], 3), 'blocked-inconclusive');
  assert.equal(classify(3, [fail, error], 3), 'blocked-inconclusive');
  assert.equal(classify(0, [{ ...pass, skipped: 1 }]), 'blocked-inconclusive');
  assert.equal(classify(null, [fail]), 'blocked-inconclusive');
  assert.equal(classify(5, [], 3), 'blocked-inconclusive');
  assert.equal(classify(0, [], 3), 'blocked-inconclusive');
  assert.equal(classify(5, [pass, error], 3), 'blocked-inconclusive');
  assert.equal(classify(5, [pass, { ...pass, skipped: 1 }], 3), 'blocked-inconclusive');
  assert.equal(classify(0, [pass, pass, pass], 3), 'pass');
});
