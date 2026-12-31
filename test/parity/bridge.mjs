import assert from 'node:assert/strict';
import { mkdirSync, readFileSync, statSync, symlinkSync, unlinkSync, utimesSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { audit, ledgerPath, receiptId, record, withFileLock } from '../../src/store.ts';
import { canonicalJson, diagnostic } from '../../src/vendor/ledger.ts';
import { redact } from '../../src/vendor/security/redact.ts';

const [repo, command, arg] = process.argv.slice(2);
process.env = {};
if (command === 'verify') {
  const result = audit(repo);
  assert.equal(result.ok, true, result.reason);
  assert.equal(result.droppedTail, false);
  assert.equal(result.records.length, Number(arg));
  const replay = result.records.map(entry => canonicalJson(entry) + '\n').join('');
  assert.deepEqual(Buffer.from(replay), readFileSync(ledgerPath(repo)));
} else if (command === 'receipt') {
  const receipt = JSON.parse(readFileSync(join(repo, 'input.json'), 'utf8'));
  receipt.id = receiptId(receipt);
  record(repo, receipt);
} else if (command === 'race') {
  writeFileSync(join(repo, arg + '.ready'), '');
  for (let i = 0; i < 10; i++) {
    record(repo, { type: 'note', writer: arg, i });
  }
} else if (command === 'lock-directory') {
  const path = ledgerPath(repo);
  const lock = path + '.lock';
  mkdirSync(dirname(path), { recursive: true });
  if (arg === 'stale') {
    mkdirSync(lock);
    utimesSync(lock, 1, 1);
  }
  let entered = false;
  assert.throws(() => withFileLock(path, () => {
    entered = true;
    unlinkSync(lock);
    mkdirSync(lock);
  }), { code: 'ERR_FS_EISDIR' });
  assert.equal(entered, arg === 'release');
  assert.ok(statSync(lock).isDirectory());
} else if (command === 'redact') {
  const input = JSON.parse(readFileSync(join(repo, 'input.json'), 'utf8'));
  writeFileSync(join(repo, 'expected.json'), canonicalJson(redact(input)));
  writeFileSync(join(repo, 'diagnostic.txt'), diagnostic(input));
} else if (command === 'link-directory') {
  symlinkSync(arg, join(repo, '.proofmemory'), 'junction');
} else if (command === 'note') {
  record(repo, { type: 'note', writer: arg });
} else {
  throw new Error('Unknown bridge command');
}
