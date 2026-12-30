// Offline replay of complete saved search answers against the current ledger.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { serializeRecall } from '../src/context.ts';
import { recall } from '../src/memory.ts';
import { resolveCommit } from '../src/run.ts';

const repo = resolve(import.meta.dirname, '..');
const sessions = join(repo, 'results/transfer');
const commit = await resolveCommit(repo, 'HEAD');
let fullBytes = 0;
let briefBytes = 0;
let rules = 0;
let excerpts = 0;
let cancelled = 0;
const responses = [];
const recordedProviderUsage = [];

for (const file of readdirSync(sessions).filter(name => /^\d+-.*\.json$/.test(name))) {
  const session = JSON.parse(readFileSync(join(sessions, file), 'utf8'));
  recordedProviderUsage.push({ file, ...session.usage });
  for (const call of session.toolCalls) {
    if (!call.tool.endsWith('recall_decisions')) {
      continue;
    }
    if (call.status === 'failed') {
      cancelled++;
      continue;
    }
    const { mekoAnswer } = call.input;
    const full = await recall(repo, mekoAnswer, 'HEAD');
    const brief = await recall(repo, mekoAnswer, 'HEAD', { brief: true });
    assert.deepEqual(brief, {
      ...full,
      commit,
      rules: full.rules.map(({ id, ruleKey, claim, paths }) => ({ id, ruleKey, claim, paths })),
    });
    assert.deepEqual(full.omitted, []);
    assert.equal(full.omittedStandards, 0);
    assert.deepEqual(full.rules.map(rule => rule.id), JSON.parse(call.output).rules.map((rule: { id: string }) => rule.id));
    const fullSize = Buffer.byteLength(serializeRecall(full));
    const briefSize = Buffer.byteLength(serializeRecall(brief));
    responses.push({ file, fullBytes: fullSize, briefBytes: briefSize });
    fullBytes += fullSize;
    briefBytes += briefSize;
    rules += full.rules.length;
    excerpts += full.approvedStandards.length + full.unverifiedGuidance.length;
  }
}

assert.ok(fullBytes > 0);
const reductionPercent = 100 * (1 - briefBytes / fullBytes);
console.log(JSON.stringify({
  commit,
  recallResponseTraffic: { responses, cancelled, rules, excerpts, fullBytes, briefBytes, reductionPercent },
  recordedProviderUsage,
  newProviderUsage: null,
}, null, 2));
assert.ok(reductionPercent >= 25, 'Combined recall responses must be at least 25% smaller');
