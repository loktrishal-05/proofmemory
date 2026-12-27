import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync } from 'node:fs';

for (const file of readdirSync(new URL('../src/api/', import.meta.url))) {
  test(file + ' trims ids', async () => {
    const { handler } = await import('../src/api/' + file);
    assert.deepEqual(handler('  a1  '), { status: 200, body: { id: 'a1' } });
  });

  test(file + ' treats blank ids as missing', async () => {
    const { handler } = await import('../src/api/' + file);
    assert.deepEqual(handler('   '), handler());
  });
}
