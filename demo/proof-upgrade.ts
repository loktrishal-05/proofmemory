// Run with node demo/proof-upgrade.ts. Only the disposable shop receives a new receipt.
import assert from 'node:assert/strict';
import { writeFileSync } from 'node:fs';
import { basename } from 'node:path';
import { counter } from '../src/counter.ts';
import { receipts } from '../src/store.ts';
import { admitEnvelopeUpgrade, createShop, removeCode, removeMessage } from './fixture.ts';

export async function proofUpgrade() {
  const { repo, remove } = await createShop();
  try {
    const { original, replacement, healthy } = await admitEnvelopeUpgrade(repo);
    assert.equal(replacement.verdict, 'verified', replacement.detail);
    const current = receipts(repo);
    const patches = [removeCode, removeMessage];

    async function measure(id: string) {
      const { results, note } = await counter(repo, id, patches, healthy);
      return {
        id,
        status: current.get(id)!.status,
        caught: results.filter(result => result.outcome === 'caught').length,
        results: results.map(result => ({ ...result, patch: basename(result.patch) })),
        note,
      };
    }

    return {
      ruleKey: replacement.ruleKey,
      baseline: basename(removeMessage),
      admission: replacement.evidence!.replacement,
      mutations: patches.length,
      original: await measure(original.receipt.id),
      replacement: await measure(replacement.id),
    };
  } finally {
    remove();
  }
}

if (import.meta.main) {
  // Stable fixture commits make the replacement receipt ID reproducible.
  process.env.GIT_AUTHOR_DATE = '2026-12-30T00:00:00Z';
  process.env.GIT_COMMITTER_DATE = process.env.GIT_AUTHOR_DATE;
  const report = JSON.stringify(await proofUpgrade(), null, 2);
  writeFileSync(new URL('../results/transfer/proof-upgrade.json', import.meta.url), report + '\n');
  console.log(report);
}
