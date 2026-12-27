import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/refunds.js';

test('returns the refund id', () => {
  assert.deepEqual(handler('r1'), { status: 200, body: { id: 'r1' } });
});

test('returns a coded error when the refund id is missing', () => {
  assert.deepEqual(handler(), {
    status: 400,
    body: { error: { code: 'MISSING_ID', message: 'missing id' } },
  });
});
