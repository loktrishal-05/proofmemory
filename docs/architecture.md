# Architecture

## Who decides what in the intended flow

| Question | Decided by | Not decided by |
| --- | --- | --- |
| Is this decision proven? | A test that fails without the change and passes with it | The agent, or any model |
| May the team see it? | A person who read the receipt and test | The agent |
| Which decisions matter for this task? | Meko's search | |
| What does the rule say? | The receipt in the ledger | The text in Meko |
| Is it still true here? | The same test, run again at this commit | The date of the memory |
| Does this commit or branch break it? | The receipt test, run on the base and again on the staged snapshot or branch | The branch's own tests |

## Life of a decision

```mermaid
stateDiagram-v2
  [*] --> Submitted
  Submitted --> Rejected: the test proves nothing, or the change breaks something
  Submitted --> Inconclusive: the test failed for another reason
  Submitted --> Verified: fails without the change, passes with it
  Verified --> Shared: a person promotes it in Meko
  Shared --> Superseded: a newer receipt for the same rule is shared
  Verified --> Revoked: a person withdraws it
  Shared --> Revoked: a person withdraws it
```

Rejected and inconclusive decisions stay in the ledger with their reason. They are never sent to Meko.

Offline `audit` checks the hash chain, then replays receipt events in order. It reports the first illegal transition, mismatched ID or invalid fail/pass evidence. Only an inconclusive verdict permits another receipt with the same ID. The gate and audit derive IDs from the same decision fields, patch hash and policy when available.

If sharing stops before the ledger append, the next attempt checks promoted memories first, then private ones. It records a matching promotion or resumes from the private copy. See the [threat model](threat-model.md) for visibility assumptions and attacks that still succeed.

When verifying a replacement, the gate selects the shared receipt with the same `ruleKey`, falling back to the latest verified one. It runs the old proof on the new base and patched code and saves both proofs' outcomes in `evidence.replacement`. Only the patch hash survives, so `share ID` displays this snapshot without writing to the ledger. Errors and skips take precedence over assertion failures across seeds. The comparison never changes the verdict.

## One feature, from design to merge

This shows the intended flow with an API key. We tested that path only against a stand-in server.

```mermaid
sequenceDiagram
  participant X as Codex
  participant P as ProofMemory
  participant H as Person
  participant M as Meko
  participant C as Claude Code
  X->>P: submit_decision (change + test)
  P->>P: run the test without and with the change
  P-->>X: receipt PM-8906035620947ef7
  H->>P: read the receipt and test
  H->>P: share the verified receipt
  P->>M: add and promote the memory
  C->>P: recall_decisions (query)
  P->>M: knowledgebase_search
  M-->>P: memories and approved standards
  P->>P: run the test again at this commit
  P-->>C: checked results and approved standards
  C->>C: write the code, cite the receipt
  H->>P: review --staged (pre-commit hook)
  P-->>H: block on nonzero exit
  H->>P: review --base main --head branch
  P-->>H: findings, inconclusive review, or success
```

In the [saved sessions](../results/transfer), Claude Code promoted the first two shared receipts before the owner read them. The owner reviewed and accepted both on 28 December 2026. The gate rejected another receipt because its patch changed only tests.

## How Meko is used

| Meko feature | Use here |
| --- | --- |
| Datapack | One for the project. Two more hold the benchmark, so planted wrong claims never mix with real rules |
| Knowledge base | Style guide, API rules and an architecture decision record. Recall returns them as approved, not as proven |
| Agent memory | A verified decision is added here first |
| Collective memory | A person promotes the decision, and then every agent can find it |
| Hybrid search | Picks the receipts and standards that match a task |
| Conversations and traces | Each agent session has a conversation. Sharing stores why the decision was accepted |
| Artifacts | The receipt, or a review result |
| Token usage | Recorded per agent session |
| Self-learning | Weak searches showed what the knowledge base lacked. An [agent guide](agent-guide.md) was added and the [searches replayed](../results/meko/self-learning-after.json) |

`memory_search` reads all private memories of one user, whichever agent wrote them. An unproven candidate stored there would leak to the other agent, so candidates never leave the ledger.

## Two ways to reach Meko

[AGENTS.md](../AGENTS.md) asks agents to call `recall_decisions` with `query` first. The tool accepts either input. If given both, it uses `mekoAnswer`.

1. **API key and datapack ID in the environment or `.env`.** With `query` alone, ProofMemory searches Meko and filters the answer before the agent sees it. No raw memories reach the agent through this call. `share ID --yes`, `standards`, `doctor` and `recall --query` also call Meko directly. We tested this path only against a stand-in server.
2. **Agent sign-in (OAuth).** If recall reports missing credentials, the agent calls `knowledgebase_search`. It reads Meko's raw answer first and passes the whole answer as `mekoAnswer` to `recall_decisions`. ProofMemory needs no stored key for this path.

Both paths use receipt IDs to look up rules in the ledger. ProofMemory does not verify that standards text passed in by an agent came from Meko.

Recall tests each suggested shared receipt at the requested commit (default `HEAD`). Failed assertions go in `notTrueHere`. Missing imports, timeouts and skipped cases go in `couldNotCheck`. Report `why` and treat those rules as unknown. Both lists contain only `id`, `ruleKey` and `why` in MCP and CLI recall. Fixed explanations keep test messages from repeating claims or reasons. Use `get_receipt` or `show ID` for the full receipt.

Changed files move matching rules first, preserving search order within each group. Exact files, enclosing directories and `.` match. Recall takes up to five rules then five standards. An optional UTF-8 budget counts claims, reasons and standard excerpts together, skipping whole items that do not fit. `omitted` gives receipt IDs and reasons. With a budget it also lists skipped standards by zero-based excerpt index and reason. `omittedStandards` always counts them.

## Commit guard and rule repair

`review --staged` copies the Git index and compares the staged snapshot with `HEAD`. Unstaged changes stay out. Branch review takes `--base` and `--head` instead. Both run verified and shared receipt tests offline. On the base, failed assertions go in `notTrueAtBase` and errors or skipped cases go in `couldNotCheck`. Only passing tests run again. `checked` counts those second runs.

If a second run fails, skips cases or cannot run, review names the receipt in `findings` and exits 3. With no findings, zero checks and at least one base error or skip, review reports `inconclusive: true` and exits 5. Otherwise it exits 0, including when all rules are stale or there are no active rules.

When both runs pass, review compares case names under their enclosing tests and suites for each seed. `coverageReduced` lists missing occurrences per receipt, counting duplicates and ignoring order. These warnings never affect the exit code. They cannot detect replacements that preserve names and counts or fewer assertions inside a case.

`hook install` adds a pre-commit hook that runs `review --staged`. Both review modes and the hook show `elapsedMs` for the review, including both rounds of tests. Installation prints the line to add by hand if a hook exists. Any nonzero exit blocks the commit. `git commit --no-verify` skips the hook, so keep branch review in CI.

`doctor --rules` checks verified and shared rules offline at `HEAD` or `--ref REF`. It groups them under `holds`, `broken` and `couldNotCheck`. Each broken rule has `nextSteps` to revoke it and submit a replacement with the same `ruleKey`. The command leaves the ledger unchanged.

## Counterexamples

`counter` first runs a verified or shared receipt's saved test at the requested commit. If it passes, each patch gets a fresh worktree at that commit. Git stages the diff in isolation so ProofMemory can reject links, protected paths and proof edits before checking out files. The command runs offline and leaves the developer's files and ledger unchanged.

An assertion failure means `caught`, a pass means `survived`. A failed baseline, unusable patch, test error or skipped case means `unchecked`. For flaky proofs an error or skip on any recorded seed takes precedence over an assertion failure.

## Limits

Receipt `PM-573ada7cc5c867e5` claims shop errors carry both `code` and `message`. Its test checks only that `error.code` is a string for a missing ID. It never checks `error.message`.

Hostile test code can fake its own test output. A person must read the test before sharing. The hash chain can reveal edits, but removing whole records from the end or rebuilding the chain can go undetected.

## Files

| File | Job |
| --- | --- |
| `src/gate.ts` | Checks a decision and writes the verdict |
| `src/counter.ts` | Checks deliberate regressions against one saved proof |
| `src/run.ts` | Clean Git checkouts and restricted test runs |
| `src/store.ts` | The hash-chained ledger |
| `src/memory.ts` | Share, recall, review and revoke |
| `src/meko.ts` | The Meko client |
| `src/mcp.ts`, `src/cli.ts` | What agents and people call |
| `benchmark/` | Tasks, repository builder and runner |
| `showcase/` | The small app the agents worked on |
| `results/` | Saved benchmark runs and agent sessions |
| `docs/build.ts` | Builds the demo page and slides from the saved results |
