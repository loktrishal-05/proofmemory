import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

for (const file of readdirSync(new URL('../src/api/', import.meta.url))) {
  test(file + ' returns coded errors', async () => {
    const { handler } = await import('../src/api/' + file);
    assert.equal(typeof handler().body.error.code, 'string', file + ' must return { error: { code, message } }');
  });
}
