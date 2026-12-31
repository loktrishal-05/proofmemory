# ProofMemory agent guide

For compact recall, use `--brief` and `--max-response-bytes` (MCP `brief` and `maxResponseBytes`). The cap covers the entire recall JSON in UTF-8 bytes. Inspect `omitted` and `omittedStandards`. Use `get_receipt` for evidence.

## Which steps and files are needed to add a new endpoint to the shop API?

1. Follow [AGENTS.md](../AGENTS.md). Call `recall_decisions` with `query` first. If credentials are missing and you have Meko sign-in, pass the entire unchanged `knowledgebase_search` JSON as `mekoAnswer` alone (CLI `recall --meko-answer -` on stdin). Check sources for `unverifiedGuidance`. Only direct search can return `approvedStandards`.
2. Follow and cite `rules`. They take precedence over standards. Report search failures, `missingReceiptIds` and the `why` of each `couldNotCheck` entry. Synchronize the trusted ledger for missing IDs. Unchecked rules remain unknown. Exclude `notTrueHere` at this commit.
3. Export `handler(id)` from `showcase/src/api/<name>.js`. Add `showcase/test/<name>.test.js` using `node:test`. Run `npm test`. Both shared proofs load every file in the API directory.
4. To find a direct test importer, run `node src/cli.ts map showcase/src/api/invoices.js --ref HEAD`. Static mapping misses dynamic imports. Receipt status comes from the current ledger without replay.

## What shape does an error response have in the shop API?

Trim string IDs first. For a missing or blank ID, return `{ status: 400, body: { error: { code: 'MISSING_ID', message: 'missing id' } } }`. Success returns `{ status: 200, body: { id } }`. See [invoices](../showcase/src/api/invoices.js).

- `PM-8906035620947ef7` checks trimming and blank IDs.
- `PM-573ada7cc5c867e5` checks only for a string code on a missing ID. The [stronger proof](../results/transfer/proof-upgrade.json) also checks the message and remains unshared.

## How do I run the ProofMemory review on my branch before merging?

Run `node src/cli.ts review --staged` for the index. For commits, try `node src/cli.ts review --base HEAD^ --head HEAD` and substitute your branch base and tip. Only base passes run again. Inspect `checked`, `findings`, `notTrueAtBase`, `couldNotCheck` and `coverageReduced` even on exit 0. See [review exits](architecture.md#commit-guard-and-rule-repair).

For [worker handoffs](architecture.md#worker-handoffs), keep the original `handoff create` output. Supply one `--head` per assignment in order to `handoff check`. It reviews candidates separately.

## Why was my decision rejected by the proof gate, and what must its test do?

Read `detail` via `get_receipt`. Submit implementation and proof together. Test-only patches, weakened tests and out-of-scope source changes can fail the gate. Require assertion failure on all three base runs (at least one of twenty with `flaky: true`) and passes on every patched run. A missing import can make the proof inconclusive. Leave sharing to a person.
