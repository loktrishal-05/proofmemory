import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

function evidence() {
  const files = ['.proofmemory/ledger.jsonl'];
  for (const dir of ['results/meko', 'results/transfer']) {
    files.push(...readdirSync(dir).sort().map(name => join(dir, name)));
  }
  return new Map(files.map(file => [file, readFileSync(file)]));
}

test('offline story separates recordings, simulated workers and measured invoice proofs', () => {
  const before = evidence();
  const output = execFileSync(process.execPath, ['demo/story.ts'], { encoding: 'utf8', windowsHide: true });
  assert.deepEqual(evidence(), before);
  const lines = output.trim().split(/\r?\n/);
  const table = lines.filter(line => line.includes(' | ')).map(line => line.split(' | '));
  assert.equal(table.length, 8);
  assert.ok(table.every(row => row.length === 11));
  const [header, claude, codex, stale, current, old, replacement, harmless] = table;
  assert.equal(header[0], 'Step');
  assert.match(claude[0], /3 \(claude\)/);
  assert.match(codex[0], /4 \(codex\)/);
  for (const row of [claude, codex]) {
    assert.deepEqual(row.slice(1, 5), ['saved hosted recording', 'Meko sign-in', '-', '-']);
    assert.deepEqual(row[5].split(', ').sort(), ['PM-573ada7cc5c867e5', 'PM-8906035620947ef7']);
    assert.deepEqual(row.slice(6), ['2', '-', '2 cited, notTrueHere=0', '-', '-']);
  }
  for (const row of [stale, current, old, replacement, harmless]) {
    assert.match(row[4], /^[a-f0-9]{40}$/);
    assert.match(row[5], /^PM-[a-f0-9]{16}$/);
    assert.equal(row[7], '0');
    assert.match(row[9], /^\d+$/);
    assert.ok(parseInt(row[10], 10) > 0);
  }
  for (const row of [stale, current]) {
    assert.deepEqual(row.slice(1, 4), ['test stand-in', '1 scoped search/batch', 'simulated person report']);
    assert.equal(row[6], '1');
    assert.ok(parseInt(row[10], 10) <= 2048);
  }
  assert.equal(stale[5], current[5]);
  assert.equal(stale[8], 'review rejected');
  assert.equal(current[8], 'review verified');
  for (const row of [old, replacement, harmless]) {
    assert.equal(row[1], 'current offline replay');
  }
  assert.equal(old[4], replacement[4]);
  assert.equal(old[5], 'PM-573ada7cc5c867e5');
  assert.notEqual(old[5], replacement[5]);
  assert.equal(old[8], '1/2 caught (code, message) caught, survived');
  assert.equal(replacement[8], '2/2 caught (code, message) caught, caught');
  assert.notEqual(harmless[4], replacement[4]);
  assert.equal(harmless[5], replacement[5]);
  assert.equal(harmless[8], 'pass');
  assert.equal(lines.length - table.length, 3);
  assert.match(output, /Owner review came later.*Citations cannot establish/);
  assert.match(output, /unavailable.*API-key.*real model/);
});
