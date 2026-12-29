import assert from 'node:assert/strict';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import type { TestContext } from 'node:test';
import { audit, receiptId, record } from '../src/store.ts';
import { verifyChain } from '../src/vendor/ledger.ts';

function check(t: TestContext, ...entries: object[]) {
  const repo = mkdtempSync(join(tmpdir(), 'proofmemory-audit-'));
  t.after(() => rmSync(repo, { recursive: true, force: true }));
  for (const entry of entries) {
    record(repo, entry);
  }
  const result = audit(repo);
  assert.ok(verifyChain(result.records).ok);
  return result;
}

const before = [1, 2, 3].map(seed => ({ seed, outcome: 'fail' }));
const after = [1, 2, 3].map(seed => ({ seed, outcome: 'pass' }));
const evidence = { withoutChange: before, withChange: after };
const receipt = { type: 'receipt', id: 'a', ruleKey: 'shop', verdict: 'verified', evidence };
const share = { type: 'shared', receiptId: 'a' };
const revoke = { type: 'revoked', receiptId: 'a' };
const retry = { ...receipt, verdict: 'inconclusive' };

for (const [name, entries, reason] of [
  ['share before receipt', [share], /unknown receipt/],
  ['revoke without receipt', [revoke], /unknown receipt/],
  ['unknown event', [receipt, { ...share, type: 'restore' }], /unknown receipt event/i],
  ['invalid verdict', [{ ...receipt, verdict: 'shared' }], /verdict/],
  ['share after rejection', [{ ...receipt, verdict: 'rejected' }, share], /rejected/],
  ['share after inconclusive proof', [retry, share], /inconclusive/],
  ['share after revocation', [receipt, share, revoke, share], /revoked/],
  ['duplicate share', [receipt, share, share], /shared/],
  ['duplicate revocation', [receipt, revoke, revoke], /revoked/],
  ['resubmission after revocation', [receipt, revoke, receipt], /duplicate/i],
  ['share after replacement', [receipt, share, { ...receipt, id: 'b' }, { ...share, receiptId: 'b' }, share], /superseded/],
] as const) {
  test(`audit rejects ${name} with an intact chain`, t => {
    const result = check(t, ...entries);
    assert.equal(result.ok, false);
    assert.equal(result.firstBadSeq, entries.length);
    assert.match(result.reason!, reason);
  });
}

test('audit permits retrying an inconclusive proof and revoking a shared receipt', t => {
  assert.ok(check(t, retry, receipt, share, revoke).ok);
});

for (const [name, invalid] of [
  ['missing evidence', undefined],
  ['no failure', { ...evidence, withoutChange: after }],
  ['mixed steady outcomes', { ...evidence, withoutChange: [after[0], ...before.slice(1)] }],
  ['empty passing runs', { ...evidence, withChange: [] }],
  ['one failed run after the change', { ...evidence, withChange: [before[0], ...after.slice(1)] }],
  ['different seeds', { ...evidence, withChange: after.toReversed() }],
] as const) {
  test(`audit rejects verified proof with ${name}`, t => {
    const result = check(t, { ...receipt, evidence: invalid });
    assert.equal(result.ok, false);
    assert.match(result.reason!, /evidence/);
  });
}

test('audit accepts a flaky proof with one failure and binds the explicit flaky flag to its ID', t => {
  const fields = {
    ruleKey: 'shop', claim: 'Claim', reason: 'Reason', paths: ['src'], baseSha: 'a'.repeat(40),
    patchHash: 'b'.repeat(64), policy: 1, flaky: true,
  };
  const withChange = Array.from({ length: 20 }, (_, i) => ({ seed: i + 1, outcome: 'pass' }));
  const withoutChange = [{ seed: 1, outcome: 'fail' }, ...withChange.slice(1)];
  const proof = { ...receipt, ...fields, id: receiptId(fields), evidence: { withChange, withoutChange } };
  assert.ok(check(t, proof).ok);
  assert.match(check(t, { ...proof, flaky: false }).reason!, /ID/);
  assert.match(check(t, { ...proof, claim: 'Altered' }).reason!, /ID/);
});
