# Agent guide

This guide describes how the code works today. It adds no new rules. If it disagrees with a tested rule, follow the tested rule.

## What shape does an error response have in the shop API?

A handler returns a plain object: `{ status: 400, body: { error: { code: 'MISSING_ID', message: 'missing id' } } }`.

- Receipt `PM-573ada7cc5c867e5` claims errors carry both `code` and `message`. Its test checks only that `error.code` is a string when the id is missing. It never checks `error.message`. Three separate endpoint test files check the exact code and message.
- Receipt `PM-8906035620947ef7` tests that an id made only of spaces gives the same answer as a missing id.
- The API rules set status 400 for a missing id and 404 for an id that does not exist. No handler returns 404 yet.

## What can a receipt's test miss?

Run this from the repository root. Add `--ref REF` to check a commit other than `HEAD`.

```sh
node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-message.patch --patch showcase/counterexamples/remove-code.patch
```

Removing `error.message` from invoices survived. Removing `error.code` was caught. Caught patches do not prove the whole claim. Exit 3 means at least one patch survived, 5 means some checks were inconclusive and none survived, and 0 means all were caught. Check `why` for any `unchecked` result.

## Which steps and files are needed to add a new endpoint to the shop API?

1. Call `recall_decisions` with `query` first. Follow every rule under `rules`. If recall fails, say so.
   - With an API key and datapack ID, a query alone keeps raw memories out of the reply. We tested this path only against a stand-in server. Without a key, call `knowledgebase_search`. You see the raw answer first. Pass it in full as `mekoAnswer` to `recall_decisions`.
   - Only failed assertions appear in `notTrueHere`. Treat `couldNotCheck` as unknown and report `why`. Both lists give only `id`, `ruleKey` and a fixed explanation in `why` through MCP and the CLI. Use `get_receipt` or `show ID` for full details.
   - Optionally pass `paths: ["showcase/src/api/orders.js"]` and `maxBytes: 2048`. The CLI equivalent is `recall --query orders --path showcase/src/api/orders.js --max-bytes 2048`. Repeat `--path` for more files. Matching rules come first, otherwise search order holds.
   - Recall returns up to five rules then five document excerpts. The optional budget counts UTF-8 bytes of claims, reasons and standards. Check `omitted` for receipt IDs and reasons, plus skipped standard indexes and reasons when budgeting. `omittedStandards` gives the total.
2. Create `showcase/src/api/<name>.js`. It exports one function named `handler`.
3. Trim a text id before checking it. Return the 400 error object when it is missing, and `{ status: 200, body: { id } }` when it is valid.
4. Create `showcase/test/<name>.test.js` with `node:test`.
5. Run `npm test`. The tests for the two shared rules load every file in `showcase/src/api/`, so they check the new endpoint too.
6. Cite the receipts you followed.

Keep only endpoint files in `showcase/src/api/`.

## How do I run the ProofMemory review on my branch before merging?

- Run `node src/cli.ts audit` offline to check receipt IDs, evidence and event order. Investigate a reported line against trusted Git history. Audit never reruns proofs.
- Only direct searches can return `approvedStandards`. Check the original file before relying on caller-supplied `unverifiedGuidance`. A test can also fabricate TAP output. See the [threat model](threat-model.md).
- Before committing, run `node src/cli.ts review --staged`. It compares `HEAD` with the staged snapshot and ignores unstaged edits.
- To run that check before each commit, use `node src/cli.ts hook install`. It leaves an existing hook alone and prints the line to add. The hook blocks a commit on any nonzero exit. `git commit --no-verify` skips it.
- After committing, run `node src/cli.ts review --base main --head <branch>`. Replace `<branch>` with your branch name.

Both reviews run offline. Review and pre-commit output show the duration in `elapsedMs`. On the base, failed assertions appear in `notTrueAtBase`. Errors and skipped cases appear in `couldNotCheck`. Review runs only the passing tests again on the staged snapshot or branch. It uses the receipt's copy even if you change or delete the test.

Check `coverageReduced` in review and hook output even when the check passes. Each receipt's `missing` list names cases that disappeared, including duplicates. Removing an endpoint can trigger this warning without blocking a commit. Reusing the same names and counts or dropping assertions within one case can go unnoticed.

- Exit 3 means a second run failed, skipped cases or could not run. See `findings`.
- Exit 5 means the review was inconclusive. There were no findings, `checked` was zero and at least one base test was in `couldNotCheck`. Check its `why` and rerun the review.
- Exit 0 covers the remaining cases with no findings. Stale rules alone never block a commit. If some checks passed, still investigate any entries in `couldNotCheck`.

Run `node src/cli.ts doctor --rules` to check verified and shared rules at `HEAD` or add `--ref REF`. For each broken rule, `nextSteps` shows how to revoke it and submit a replacement with the same `ruleKey`. The command leaves the ledger unchanged. Treat `couldNotCheck` as unknown.

For a replacement, a person can preview `share ID` without `--yes`. In `receipt.evidence.replacement`, compare the old and new tests on the new decision's `base` and `changed` code. An `error` means the check was inconclusive. This read-only comparison never blocks sharing.

## Why was my decision rejected by the proof gate, and what must its test do?

The `detail` in the receipt says which check failed. The `reason` is the submitter's own explanation of the rule. Common causes:

- The patch changes only tests, or has no `.test` or `.spec` file.
- The test also passes without the change, or fails with it.
- The patch deletes a test file, adds skip, todo or only markers, or leaves a test file with fewer cases or assertions.
- The patch changes a file that is not a test and is outside the listed `paths`.
- A test file that passed before now fails or skips more cases.

The test must use `node:test`. Without the change it must fail on an assertion in all three runs, or in at least one of 20 runs when `flaky` is true. With the change it must pass every run. If it fails for another reason, such as a missing import, the verdict is `inconclusive` instead of `rejected`.
