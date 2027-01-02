# Shop API showcase

A small synthetic app. ProofMemory uses it to show two agents sharing decisions in this repository. All data is made up.

## Proving style and response shape

Each patch pairs a source edit with one `node:test` assertion test. The gate runs the same test on both versions. It must fail by assertion on the original and pass after the edit.

- [Coding convention](proofs/style.patch) reads the orders handler as text and checks that each single-line `if` guard opens a braced block. The original trim guard has no braces.
- [API contract](proofs/contract.patch) calls the customers handler with a numeric ID. It checks the complete 400 response, including the nested error code and message. The original handler returns 200.

From the repository root, run `go test ./internal/gate -run TestShowcaseProofs -v` to check both patches against the same base. To submit one separately, use the patch file's text as `patch`, the current commit as `baseSha` and `["showcase/src/api"]` as `paths` in a decision.
