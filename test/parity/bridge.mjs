import assert from 'node:assert/strict';
import { readFileSync, symlinkSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { audit, ledgerPath, receiptId, record } from '../../src/store.ts';
import { canonicalJson } from '../../src/vendor/ledger.ts';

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
} else if (command === 'link-directory') {
  symlinkSync(arg, join(repo, '.proofmemory'), 'junction');
} else if (command === 'note') {
  record(repo, { type: 'note', writer: arg });
} else {
  throw new Error('Unknown bridge command');
}
