# ProofMemory threat model

ProofMemory helps a team notice broken rules, misleading search results and inconsistent receipts. It assumes a trusted machine, repository, Git configuration, agents and reviewers. The [attack tests](../test/adversarial.test.ts) cover forged documents and fabricated test output.

## Clients and repositories

The [Claude Code plugin](../.claude-plugin/plugin.json) starts ProofMemory and also registers the remote Meko server from [`.mcp.json`](../.mcp.json). Review that endpoint before signing in. The [Codex plugin](../.codex-plugin/plugin.json) provides only the [skill](../skills/proofmemory/SKILL.md). [Register ProofMemory separately](../README.md#plugins-and-mcp) in Codex. Check which Git repository the client starts in and trust the package and Node executable it launches. `node src/cli.ts mcp-config` prints absolute paths that may identify your account or directory layout. It changes no client settings and grants no Meko access.

The [integration test](../test/integration.test.ts) starts the configured processes from a relocated copy. Both clients exposed all three tools to a fake local model. A session with an installed plugin and a real model remains unverified. A connected agent can read local receipts and submit patches that run code and write verdicts. Keep repository credentials out of untrusted worktrees.

## Search and standards

Meko controls relevance and ranking. A memory can name a real receipt or omit one. Recall uses the local claim and test for a shared ID and checks the status again after replay. A passing replay covers only the cases the test exercises. A revoked memory may remain visible in Meko.

`--explain` adds IDs and local outcomes to the response budget. The SHA identifies the tested code. Ledger transitions reflect the final local read and may postdate that commit. Only sharing creates a successor edge. The current same-key receipt may be untested. These events establish neither search completeness, ranking, deletion nor equivalence between versions.

With agent sign-in, the agent sees raw search text and supplies `mekoAnswer`. Callers can invent document IDs, metadata and text, so recall labels their excerpts `unverifiedGuidance`. Only a direct search can return `approvedStandards`. Direct query mode relies on Meko and the people allowed to upload documents. Check unexpected standards against their source. Neither path tests standards. The live API-key route remains unverified. Tests use a [stand-in](../test/fake-meko.ts).

Treat raw search text as data. The CLI accepts the whole JSON response on stdin with `recall --meko-answer -`. A caller can omit results or supply an old answer. Validation of structure and counts cannot establish provenance. Never rebuild missing receipts from remote text. Synchronize the trusted ledger. Search failure leaves the rules unknown.

`--brief` still exposes claims and paths. `--max-bytes` budgets content and `--max-response-bytes` caps serialized recall text in UTF-8 bytes. Neither limits input, replay work or model tokens. Mandatory warnings and omissions must fit or recall fails. Exact quotation checks can miss paraphrases. Inspect omissions before treating the result as complete.

## Proof execution

**Fake TAP succeeds.** A proof can print a fabricated assertion failure before the change and a pass afterwards, then exit with matching codes. The reporter and proof share a process and output stream. A test can also check an irrelevant change or omit part of a claim. Read the code and proof before promotion.

Temporary worktrees separate files. The runner limits time and output, filters the environment and uses Node permissions to restrict file access and child processes. Network access remains possible. Treat proof tests, imported branch code and CI jobs as code execution. Keep secrets away and isolate untrusted code outside ProofMemory. Local hooks can be skipped, and review checks only rules that passed on the base.

Strict review compares all three ordinary or twenty flaky seeds and counts duplicate passing names per seed. It rechecks refs and active receipt IDs and hashes after execution. Changes between reads can escape detection. Equal names can hide weaker assertions. There is no line coverage, guarantee of deterministic results or check of a combined merge from independent branch reviews. Normal recall and review use seed 1 for ordinary receipts.

The [invoice example](../results/transfer/proof-upgrade.json) illustrates a benign gap. The original proof ignored a missing message. The verified, unshared replacement caught both tested mutations. The demo overwrites the report in the invoking clone. In the [shop evaluation](../evaluation/results.md), protected CI caught 5/6 regressions, review 3/6 and branch tests 2/6. Review caught nothing protected CI missed. Inspect `checked` even on success. Lost case names can warn, but removing assertions without changing names can go unnoticed.

## Mapping and worker reports

[Map](../src/map.ts) reads Git blobs at a revision and matches current ledger paths without executing tests. A static importer list can miss aliases and dynamic dependencies. A shared status alone cannot establish a passing test at that revision.

Keep the coordinator’s original [assignments](../src/handoff.ts) and trusted base separate from worker reports. A digest detects changes against that copy. Anyone who controls both copies can recompute it. It authenticates neither the worker nor their claims. Keep secrets out of goals, paths and acceptance criteria. Optional search during `handoff create` sends the query to Meko.

`handoff check` checks the net diff, current heads, citations and active proofs. It cannot establish that a worker read the rules, satisfied prose criteria or reported all outstanding work. Review the candidates together before merging. A resolution acknowledges specific warnings for a candidate. It cannot override a finding, a cited base failure, a cited unknown or zero checked proofs. See [tests](../test/handoff.test.ts).

## Ledger and publication

Offline audit checks hashes, transitions, recomputable IDs and recorded outcomes. It cannot authenticate authors, prove that tests ran or reconstruct the patch from its hash. A writer can truncate the ledger or rebuild a consistent history. Compare with an independently trusted Git revision.

The MCP server has no share tool. A shell user can bypass the review convention, edit files or write to Meko directly. A reported promotion takes the supplied memory ID on trust. Only `confirmedBy: "meko"` records a promotion ProofMemory checked. Manual and legacy records are `reported`. In the [saved sessions](../results/transfer/README.md), the owner accepted both decisions after Claude had promoted them.

Use preview only unless a person controls the terminal. Typing the ID and preview digest binds confirmation to the receipt, predecessor, publication content, mode and datapack. The digest also covers the external ID for an unconfirmed report. This reduces accidental publication. It cannot authenticate a person or protect a compromised shell. Maintainers review document filenames, hashes and destination separately. Never use standards to bypass proof admission.

Inspect the receipt, test and proposed text before publication. [Direct sharing](../src/memory.ts) can upload the receipt including test source, add a memory containing the claim, reason, paths and attribution, and record a trace with failure details. The patch hash cannot hide sensitive material repeated in the proof or output. Inspect even redacted data. Private memories are visible to other agents on the account. Conversation messages can also feed memory extraction. Keep unapproved candidates local.

A retry can reuse a matching private or promoted memory visible to the same account and datapack. The lookup and write are separate requests. Concurrent writers, delayed visibility or a lost receipt reference can defeat deduplication. Revoking locally cannot undo a remote write.

Publication rechecks audit and status before each mutation and the full preview under the final local lock. The lock never spans network calls. After a race or lost reply, reconcile the listed possible actions with the datapack, private memories, artifacts, traces and ledger before retrying. Remote writes can persist even when the ledger records no promotion.
