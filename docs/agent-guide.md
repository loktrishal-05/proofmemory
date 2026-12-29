# Agent guide

This guide describes how the code works today. It adds no new rules. If it disagrees with a tested rule, follow the tested rule.

## What shape does an error response have in the shop API?

A handler returns a plain object: `{ status: 400, body: { error: { code: 'MISSING_ID', message: 'missing id' } } }`.

- Receipt `PM-573ada7cc5c867e5` tests that `error.code` is text when the id is missing.
- Receipt `PM-8906035620947ef7` tests that an id made only of spaces gives the same answer as a missing id.
- The error rule (`PM-573ada7cc5c867e5`) asks for a `message` too, but its test does not check it. Three endpoint test files check the exact code and message.
- The API rules set status 400 for a missing id and 404 for an id that does not exist. No handler returns 404 yet.

## Which steps and files are needed to add a new endpoint to the shop API?

1. Call `recall_decisions` with `query` first. Follow every rule under `rules`. If recall fails, say so.
   - With an API key and datapack ID, a query alone keeps raw memories out of the reply. We tested this path only against a stand-in server. Without a key, call `knowledgebase_search`. You see the raw answer first. Pass it in full as `mekoAnswer` to `recall_decisions`.
   - Only failed assertions appear in `notTrueHere`. Treat `couldNotCheck` as unknown and report the reason in `why`.
   - Recall checks every suggested shared receipt and returns the first five passing rules in search order. `omitted` lists the remaining passing receipt ids and the reason for each omission. `omittedStandards` counts approved standards beyond the first five.
2. Create `showcase/src/api/<name>.js`. It exports one function named `handler`.
3. Trim a text id before checking it. Return the 400 error object when it is missing, and `{ status: 200, body: { id } }` when it is valid.
4. Create `showcase/test/<name>.test.js` with `node:test`.
5. Run `npm test`. The tests for the two shared rules load every file in `showcase/src/api/`, so they check the new endpoint too.
6. Cite the receipts you followed.

Keep only endpoint files in `showcase/src/api/`.

## How do I run the ProofMemory review on my branch before merging?

- Before committing, run `node src/cli.ts review --staged`. It compares `HEAD` with the staged snapshot and ignores unstaged edits.
- To run that check before each commit, use `node src/cli.ts hook install`. It leaves an existing hook alone and prints the line to add. The hook blocks a commit on any nonzero exit. `git commit --no-verify` skips it.
- After committing, run `node src/cli.ts review --base main --head <branch>`. Replace `<branch>` with your branch name.

Both reviews run offline. They replay verified and shared tests on the base. Tests that do not pass there appear in `notTrueAtBase`. Review runs only the passing tests again on the staged snapshot or branch. It uses the receipt's copy even if you change or delete the test.

Exit code 0 means no findings. For a review report with exit code 3, `findings` lists the receipts whose tests failed, skipped cases or could not run on the second check.

Run `node src/cli.ts doctor --rules` to check verified and shared rules at `HEAD` or add `--ref REF`. For each broken rule, `nextSteps` shows how to revoke it and submit a replacement with the same `ruleKey`. The command leaves the ledger unchanged. Treat `couldNotCheck` as unknown.

## Why was my decision rejected by the proof gate, and what must its test do?

The `detail` in the receipt says which check failed. The `reason` is the submitter's own explanation of the rule. Common causes:

- The patch changes only tests, or has no `.test` or `.spec` file.
- The test also passes without the change, or fails with it.
- The patch deletes a test file, adds skip, todo or only markers, or leaves a test file with fewer cases or assertions.
- The patch changes a file that is not a test and is outside the listed `paths`.
- A test file that passed before now fails or skips more cases.

The test must use `node:test`. Without the change it must fail on an assertion in all three runs, or in at least one of 20 runs when `flaky` is true. With the change it must pass every run. If it fails for another reason, such as a missing import, the verdict is `inconclusive` instead of `rejected`.
