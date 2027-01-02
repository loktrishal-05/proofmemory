import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

for (const file of readdirSync(new URL('../src/api/', import.meta.url))) {
  test(file + ' returns coded errors with a message', async () => {
    const { handler } = await import('../src/api/' + file);
    const { error } = handler().body;
    assert.equal(typeof error.code, 'string', file + ' must return { error: { code, message } }');
    assert.equal(typeof error.message, 'string', file + ' must return { error: { code, message } }');
  });
}
