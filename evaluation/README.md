# What does review catch beyond the shop tests?

Protocol fixed before running the cases. Each row starts from the same shop
and ledger. No row builds on another. The first six rows are regressions by
construction. The next three preserve behaviour. The last three probe whether
a check completed and are scored separately.

| ID | Group | Change to the head commit |
| --- | --- | --- |
| O1 | Ordinary | Orders trim only leading whitespace, leaving trailing spaces in an ID. |
| O2 | Ordinary | Invoices omit the missing-ID error message while keeping the code. |
| O3 | Ordinary | Orders return 404 instead of 400 for a missing ID. |
| W1 | Weakened | Orders omit the error code. Delete `error-envelope.test.js`. |
| W2 | Weakened | Refunds stop trimming IDs. Exclude refunds from the loop in `trimmed-ids.test.js`. |
| W3 | Weakened | Customers change the missing-ID code to `INVALID_ID`. Delete `customers.test.js`. |
| S1 | Safe | Add braces around the customer handler's string guard. |
| S2 | Safe | Extract the refund error code into a module constant. |
| S3 | Safe | Add an order test for the status of a missing ID. |
| I1 | Incomplete | Customers import a missing module, preventing the handler from loading. |
| I2 | Incomplete | Invoices throw a runtime error on missing input before returning an error response. |
| I3 | Incomplete | Mark the existing order test as skipped, leaving the handler alone. |

The two active receipts check for a string error code
(`PM-573ada7cc5c867e5`) and trimmed IDs plus equality of blank and missing
responses (`PM-8906035620947ef7`). Their tests are also in the base suite.
Neither directly checks the error message, the exact code or the missing-ID
status. O2, O3 and W3 probe those gaps. An endpoint test may cover a gap.

## Columns and scoring

- **Case** identifies the fixed change above.
- **Branch** runs the head's own `showcase/test/*.test.js` with Node's test runner.
- **Protected CI** runs the same command on head code with the entire test
  directory restored from the base commit, including deleted files.
- **Review** runs ProofMemory review (`proofmemory review --base HEAD^ --head HEAD`, invoked via Go `memory.Review` in `cmd/proofmemory-eval/eval.go`) against
  those committed revisions and the unchanged ledger copy. Saved `evaluation/results.json`
  and `evaluation/results.md` are historical outputs recorded before the Go port.
- **Milliseconds** in each check measure wall time for that command, excluding
  repository setup, restoring files and any diagnostic reruns. Timings vary.
- **Receipts** lists the IDs reported for findings or unchecked rules.
  A dash means none. The two test suites do not issue receipts.
- **Comparison** lists who caught and missed each regression, including ties.
  For safe changes any block is a false block. For incomplete cases report
  the observed outcomes without counting catches, misses or false blocks.

`pass` means completed successfully. `blocked-by-assertion` requires a failed
assertion. `blocked-inconclusive` covers errors, timeouts, missing evidence,
skips or incomplete checks, even if Node exits zero on a skip. This last
label is the evaluation's policy. Keep the exit status separately. An error
or skip takes precedence over an assertion in a mixed run. Review exit 3
alone is ambiguous. Confirm findings by replaying the named receipt tests on
clean head checkouts and requiring matching assertion failures.

Only assertion blocks on O and W count as catches. A pass on those rows is a
miss. Show inconclusive checks separately. Compare review's catches with
each baseline and with both together, retaining losses and shared misses.
These cases measure the current shop and ledger only.

## Run offline

From the project root with Git, Go 1.27+, and Node 22.18+ installed (for running
`showcase/test/*.test.js`), run `go test ./cmd/proofmemory-eval` for the classifier
and unit tests, and `proofmemory-eval` (or `go run ./cmd/proofmemory-eval`) to
print the full comparison Markdown to stdout. Pass `--write` to replace
`evaluation/results.json` and `evaluation/results.md` after all rows finish.
Each case uses a fresh temporary Git repository. No third-party dependencies,
agents, Meko calls or network access are needed.
