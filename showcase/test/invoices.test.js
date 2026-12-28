import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/invoices.js';

test('returns the trimmed invoice id', () => {
  assert.deepEqual(handler('  inv-42  '), { status: 200, body: { id: 'inv-42' } });
});

test('returns a structured error for a missing or blank invoice id', () => {
  for (const id of [undefined, null, '', '   ']) {
    assert.deepEqual(handler(id), {
      status: 400,
      body: { error: { code: 'MISSING_ID', message: 'missing id' } },
    });
  }
});
