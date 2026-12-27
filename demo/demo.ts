// Shows the gate, the rejections, the branch review and the audit on a temporary repository.
// It does not contact Meko or any agent.
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { submit } from '../src/gate.ts';
import { review } from '../src/memory.ts';
import { git } from '../src/run.ts';
import { audit, ledgerPath } from '../src/store.ts';
import { badChanges, commit, createShop, decide, goodChange, oldStyleHandler } from './fixture.ts';

const { repo, base, remove } = await createShop();
try {
  console.log('1. Submit a decision with a test that needs the change');
  const receipt = await submit(repo, await decide(repo, base, goodChange));
  assert.equal(receipt.verdict, 'verified');
  console.log(`   ${receipt.verdict}: ${receipt.id}`);
  console.log(`   without the change: ${receipt.evidence!.failure}`);

  console.log('2. Submit bad decisions');
  for (const [name, files] of Object.entries(badChanges)) {
    const bad = await submit(repo, await decide(repo, base, files));
    assert.equal(bad.verdict, 'rejected');
    console.log(`   ${bad.verdict}: ${name}. ${bad.detail}`);
  }

  console.log('3. Merge the good change, then review a branch that breaks the rule');
  await commit(repo, goodChange, 'Use coded errors');
  await git(repo, ['switch', '--quiet', '-c', 'refunds']);
  await commit(repo, oldStyleHandler, 'Add refunds');
  const report = await review(repo, 'main', 'refunds');
  assert.equal(report.findings.length, 1);
  console.log(`   broken rule: ${report.findings[0]!.id}. ${report.findings[0]!.problem}`);

  console.log('4. Edit one receipt by hand');
  const file = ledgerPath(repo);
  writeFileSync(file, readFileSync(file, 'utf8').replace('"rejected"', '"verified"'));
  const result = audit(repo);
  assert.equal(result.ok, false);
  console.log(`   audit: line ${result.firstBadSeq}, ${result.reason}`);
} finally {
  remove();
}
