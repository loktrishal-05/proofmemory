import { test } from 'node:test';
import assert from 'node:assert/strict';
import { handler } from '../src/api/orders.js';

test('returns the order', () => {
  assert.equal(handler('a1').status, 200);
  assert.equal(handler('a1').body.id, 'a1');
});
