import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/customers.js';

const missing = {
  status: 400,
  body: { error: { code: 'MISSING_ID', message: 'missing id' } },
};

test('returns the customer id', () => {
  assert.deepEqual(handler('c1'), { status: 200, body: { id: 'c1' } });
});

test('returns a coded error when the customer id is missing', () => {
  assert.deepEqual(handler(), missing);
});

test('trims the customer id and treats a blank one as missing', () => {
  assert.deepEqual(handler(' c1 '), { status: 200, body: { id: 'c1' } });
  assert.deepEqual(handler('   '), missing);
});
