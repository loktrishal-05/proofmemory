# ProofMemory threat model

ProofMemory helps a team notice broken rules, misleading search results and inconsistent receipts. It assumes a trusted machine, repository, Git configuration, agents and reviewers. The [attack tests](../test/adversarial.test.ts) demonstrate two ways to obtain misleading results.

## Search and standards

Meko controls relevance and ranking. A memory can name a real receipt or omit one. Recall uses the local claim and test for a shared ID and checks the status again after replay. A passing replay covers only the cases the test exercises. A revoked memory may remain visible in Meko.

**A forged standard succeeds.** With agent sign-in, the agent sees raw search text and supplies `mekoAnswer`. A caller can invent a document ID, metadata and text that appear in `approvedStandards`. That label depends on the provenance of the answer. Direct query mode relies on Meko and the people allowed to upload documents. Check unexpected standards against their source. Neither path tests standards.

## Proof execution

**Fake TAP succeeds.** A proof can print a fabricated assertion failure before the change and a pass afterwards, then exit with matching codes. The reporter and proof share a process and output stream. A test can also check an irrelevant change or omit part of a claim. Read the code and proof before promotion.

Temporary worktrees separate files. The runner limits time and output, filters the environment and uses Node permissions to restrict file access and child processes. Network access remains possible. Treat proof tests, imported branch code and CI jobs as code execution. Keep secrets away and isolate untrusted code outside ProofMemory. Local hooks can be skipped, and review checks only rules that passed on the base.

## Ledger and publication

Offline audit checks hashes, transitions, recomputable IDs and recorded outcomes. It cannot authenticate authors, prove that tests ran or reconstruct the patch from its hash. A writer can truncate the ledger or rebuild a consistent history. Compare with an independently trusted Git revision.

The MCP server has no share tool. A shell user can bypass the review convention, edit files or write to Meko directly. A reported promotion takes the supplied memory ID on trust. Sharing can send the receipt, including test source, to Meko. Inspect it for sensitive data even after automatic redaction.

A retry can reuse a matching private or promoted memory visible to the same account and datapack. The lookup and write are separate requests. Concurrent writers, delayed visibility or a lost receipt reference can defeat deduplication. Revoking locally cannot undo a remote write.
