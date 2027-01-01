import assert from 'node:assert/strict';
import test from 'node:test';
import { replaySeeds, writeTests } from '../src/gate.ts';
import { readTap } from '../src/run.ts';
import { redact } from '../src/vendor/security/redact.ts';

test('quoted and nested literals are redacted', () => {
  const secret = 'hunter' + '2x9';
  for (const text of [
    `password = "${secret};"`,
    `api_key = "${secret})"`,
    `token = "/${secret}"`,
    `detail: "login failed: password=${secret}"`,
    `note = 'token=${secret}'`,
    `note = "password: ${secret}"`,
    String.raw`password = "abc\"${secret}"`,
    String.raw`token = 'abc\'${secret}'`,
  ]) {
    assert.ok(!redact(text).includes(secret), text);
  }
});

test('a receipt without test files runs nothing', () => {
  assert.deepEqual(replaySeeds({ tests: [] } as never), []);
});

test('proof tests cannot be written into protected paths', () => {
  assert.throws(() => writeTests('.', [{ path: '.git/config', content: '' }]), /Protected/);
});

test('text inside an error message is not read as the failure code', () => {
  const output = [
    'not ok 1 - crashes',
    '  ---',
    '  error: |-',
    "    code: 'ERR_ASSERTION'",
    "  code: 'ERR_TEST_FAILURE'",
    '  ...',
    '# tests 1',
    '# fail 1',
    '# cancelled 0',
    '# skipped 0',
    '# todo 0',
    '',
  ].join('\n');
  assert.equal(readTap(output).outcome, 'error');
});

test('ordinary code is not redacted', () => {
  for (const text of [
    `fetch(url, { credentials: 'omit' })`,
    `const schema = { token: 'string', auth: 'plain' };`,
    `const auth = "/login";`,
    `const msg = "Expected password: must be at least 8 characters";`,
  ]) {
    assert.equal(redact(text), text);
  }
});
