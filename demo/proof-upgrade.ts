// Run with node demo/proof-upgrade.ts. Only the disposable shop receives a new receipt.
import assert from 'node:assert/strict';
import { writeFileSync } from 'node:fs';
import { basename } from 'node:path';
import { counter } from '../src/counter.ts';
import { receipts } from '../src/store.ts';
import { admitEnvelopeUpgrade, createShop, removeCode, removeMessage } from './fixture.ts';

const patches = [removeCode, removeMessage];

export async function measureProof(repo: string, id: string, healthy: string) {
  const { status } = receipts(repo).get(id)!;
  const { results, note } = await counter(repo, id, patches, healthy);
  return {
    id,
    status,
    caught: results.filter(result => result.outcome === 'caught').length,
    results: results.map(result => ({ ...result, patch: basename(result.patch) })),
    note,
  };
}

export async function proofUpgrade() {
  const { repo, remove } = await createShop();
  try {
    const { original, replacement, healthy } = await admitEnvelopeUpgrade(repo);
    assert.equal(replacement.verdict, 'verified', replacement.detail);

    return {
      ruleKey: replacement.ruleKey,
      baseline: basename(removeMessage),
      admission: replacement.evidence!.replacement,
      mutations: patches.length,
      original: await measureProof(repo, original.receipt.id, healthy),
      replacement: await measureProof(repo, replacement.id, healthy),
    };
  } finally {
    remove();
  }
}

// Stable fixture commits make the replacement receipt ID reproducible.
export function useFixtureDates() {
  process.env.GIT_AUTHOR_DATE = '2026-12-30T00:00:00Z';
  process.env.GIT_COMMITTER_DATE = process.env.GIT_AUTHOR_DATE;
}

if (import.meta.main) {
  useFixtureDates();
  const report = JSON.stringify(await proofUpgrade(), null, 2);
  writeFileSync(new URL('../results/transfer/proof-upgrade.json', import.meta.url), report + '\n');
  console.log(report);
}
