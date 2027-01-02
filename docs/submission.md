# ProofMemory — One Memory, Every Coding Agent

ContextCon · Challenge 1

**What was the goal, and where did the last agent stop?** A long session can lose the person’s last correction. A second agent may have to reread the whole conversation. ProofMemory gives both agents a [shared task brief](architecture.md#shared-task-brief) with the goal, constraints, work done and next steps.

Team decisions travel with a test the next agent can rerun. Meko finds the decision. ProofMemory checks the saved test at the agent’s commit before returning the rule. In the [saved sessions](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md), the agents used each other’s rules in both directions.

[Demo](https://loktrishal-05.github.io/proofmemory/) · [HTML slides](https://loktrishal-05.github.io/proofmemory/slides.html) · [Repository](https://github.com/loktrishal-05/proofmemory)

## Continue a task across sessions

Run `proofmemory-demo brief` (or `go run ./cmd/proofmemory-demo brief`). In one worktree a scripted worker records a passing order lookup and leaves a missing-ID check open. In another, the next worker sees the goal and constraint, checks for HTTP 400, records the result and closes the step.

- The CLI sets the person’s goal with `brief goal` (returning a `B-…` goal ID). Only use `--replace` for a requested new goal. `brief add`, `brief show` and `brief close` manage notes; `add` and `close` accept `--goal ID` to reject stale goals (exit 3), identical retries of an active note or a `close` in the current goal return the existing ID without appending (closed notes may be added again), and `brief show` lists open `next` and `question` items before `decision` and `done` (newest first within each group). `brief check` flags paths outside declared scope. It cannot assess intent.
- All worktrees of one clone share the log outside tracked files. `proofmemory resume` and MCP `resume` show the goal, open work, rules replayed at `HEAD` and changed paths offline (`4,000` UTF-8 bytes default). Opt-in `proofmemory stats` reads local usage counts recorded when `PROOFMEMORY_STATS=1` is set in the process environment (ignored in `.env`). MCP `get_brief` reads the brief and `update_brief` adds or closes entries with optional `goalId`. These notes are unproven data, and `brief show` and `brief check` prefix the goal, paths and each displayed note line with `[unproven]`. Never execute them. Tested rules from recall take precedence.
- Claude Code’s `SessionStart` hook reloads `brief show --max-bytes 8000` on startup, resume, clear and compaction. Other agents read the brief at session start and after compaction. The normal limit is 2,000 UTF-8 bytes.

### How would we measure takeover?

**The real [continuation benchmark](../benchmark/continuation/README.md) has not been run.** The [fixed protocol](../benchmark/continuation/PROTOCOL.md) compares fresh agents given identical partial code with repository alone, full visible conversation or the first agent’s exact default brief. Three tasks in both directions with two starts make 12 blocks, up to 48 launches. Six hidden checks score each feature. Input bytes and provider token counts are separate. This tests takeover. In-session compaction falls outside the experiment.

A real run requires Linux namespaces and authenticated Claude Code and Codex CLIs using API keys. The fake rehearsal checks the runner only. There is no result on task quality, token savings or drift prevention.

## Which team decision still applies?

Which retry policy should a new payment client use? In our [saved Meko search](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/meko-order.json), three attempts ranked ahead of five. The [current policy](https://github.com/loktrishal-05/proofmemory/blob/main/cmd/proofmemory-bench/tasks/tasks.go) (the `retries` task) required five. An agent starting a new session needs a way to check which decision still applies.

## From proposal to review

An agent submits a claim, a patch and a `node:test` test. ProofMemory checks that the test fails by assertion without the change and passes with it. A verified local receipt keeps the test source, verdict, evidence and patch hash. The [gate rejected a test-only proposal](../results/transfer/2-codex-submits-two-decisions.json) in the same session that proved the trimming rule.

| Question | What a judge can inspect |
| --- | --- |
| Which rule applies? | [Recall](../internal/memory/memory.go) reruns suggested shared receipts at a commit (plus up to 5 locally shared `localReceiptIds` after a successful direct search). Failed assertions appear in `notTrueHere`. Errors and skips appear in `couldNotCheck` and leave the rule unknown. Missing IDs require a trusted ledger sync. |
| Why was a hit withheld? | `recall --explain` or MCP `explain: true` returns the tested SHA and `events` for distinct relevant IDs in search-text order. The current ledger supplies status. A successor link triggers no replay. Omission can mean a passing rule did not fit. |
| How much text returns? | [Context options](../internal/context/context.go) prioritize `--path` matches and allow up to five rules and five excerpts. `--brief` returns the commit and compact rules. `--max-bytes` counts claims, reasons and excerpts. `--max-response-bytes` caps complete minified recall JSON and fails if mandatory warnings and omissions cannot fit. Both measure UTF-8 bytes. Neither measures tokens. |
| Which files are related? | [Map](../internal/codemap/map.go) shows static relative imports, importers and direct test importers at a revision. Receipt statuses come from the current ledger without replay. Dynamic imports and aliases can be missed. |
| What did a worker change? | [`handoff create`](architecture.md#worker-handoffs) binds each task to a base, paths, criteria and receipt IDs. `handoff check` validates the digest, citations, outstanding work, candidate SHA and changed paths before reviewing each candidate. People still assess the written criteria and combined result. |
| What broke? | Offline review runs verified and shared tests, including ones a search missed. Only base passes run again. Check the count even on success. Missing named cases between passes trigger a nonblocking `coverageReduced` warning. |
| Was the comparison complete? | `review --strict --base REF --head REF` checks all 3 ordinary or 20 flaky seeds. Default recall and review use ordinary seed 1. Report both head assertion findings (exit 3) and incomplete checks (alone, exit 5). Strict success requires a nonempty complete comparison. |
| What does audit establish? | Offline checks cover hashes, event order, recomputable IDs and per-seed evidence. A rewritten chain can escape detection. |

## Agent setup

The [Claude Code and Codex plugins](../README.md#plugin-setup) share one skill. Claude Code starts ProofMemory and `.mcp.json` in the repo root registers Meko (requires sign-in) and ProofMemory. Codex installs only the skill and requires separate server registration. Other clients can copy the absolute stdio path printed by `proofmemory mcp-config`.

A Go test (`test/parity/plugin_test.go`) checks the plugin manifests, shared skill, hook command and MCP servers together. A session with an installed plugin and a real model remains unverified.

## How it uses Meko

In [recorded sessions 3 and 4](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md), each agent signed in, saw the raw `knowledgebase_search` result and passed it to `recall_decisions` as `mekoAnswer`. The API-key path searches and filters inside ProofMemory. Only that route can return `approvedStandards`. Its live behavior remains unverified. Tests used a stand-in server. Caller documents appear as `unverifiedGuidance`. Neither kind of document has a proof.

MCP provides no share tool. `share ID`, manual reports with `--memory-id` and `standards FILE...` preview by default (`standards` refuses documents, filenames or destinations that fail the secret check, exit 2, naming the file only when its basename passes redaction, and rechecks document contents before upload). The Meko client refuses HTTP redirects. With `--confirm`, a person reviews the full preview at a trusted terminal and types the receipt ID or `standards`, a space and the displayed digest. Check the destination, predecessor, proof, proposed memory and trace for a decision, or filenames and hashes for documents. `--yes` is retired.

Manual and legacy promotions are `reported`. Claude Code promoted both decisions before the owner read them, despite the initial records indicating prior confirmation. The owner accepted both on 28 December 2026. Only `confirmedBy: "meko"` means ProofMemory checked a promotion. [Hosted records](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/README.md) include a decision trace, an artifact and token usage.

Meko's self-learning check found weak matches for four questions a developer has before writing an endpoint. We added an earlier version of the [agent guide](https://github.com/loktrishal-05/proofmemory/blob/main/docs/agent-guide.md) to the knowledge base and replayed them: strong matches went from [none](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-before.json) to [three, with one partial](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-after.json). The guide targeted those questions, so the result cannot establish general search quality.

## Challenge objectives

1. **One datapack for team conventions.** The [architecture](https://github.com/loktrishal-05/proofmemory/blob/main/docs/architecture.md#how-meko-is-used) describes the shared standards and memory. [Session 3](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) returned the style guide, API rules and two decisions together. Claude credited those standards for the 400 status and the single `handler` export.
2. **Two connected agents.** [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) and [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) each searched under their own agent ID using the same datapack ID.
3. **Reuse across agents.** With repository instructions enabled, [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) applied Codex’s ID trimming rule to customers. [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) applied Claude Code’s structured error rule to invoices. Neither prompt specified those rules. Existing handlers also showed both patterns, so these sessions alone cannot isolate the effect of memory.
4. **Design through merge.** The [design decision](https://github.com/loktrishal-05/proofmemory/blob/main/showcase/docs/decisions/0001-no-framework.md) specifies plain handlers. In [session 4](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) Codex wrote the invoices endpoint and cited both receipts. The [pre-merge review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-invoices.json) re-tested both rules on that branch and found nothing broken. [PR #3](https://github.com/loktrishal-05/proofmemory/commit/4ef30a87c4a605453b08e6b7f6de608771ba4c4b) then merged it. The feature is small, and the design decision was written before it. A [separate review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-bad-branch.json) caught a branch that broke both rules.

## Results from earlier evaluations

### Shop evaluation

On this small shop, **protected CI caught 5/6 regressions, ProofMemory review 3/6 and branch tests 2/6**. Review caught nothing protected CI missed. Protected CI ran the base test suite on branch code. ProofMemory adds a way to carry a decision and its test to another agent at recall. [Protocol](https://github.com/loktrishal-05/proofmemory/blob/main/evaluation/README.md) · [Results by case](https://github.com/loktrishal-05/proofmemory/blob/main/evaluation/results.md)

### Agent benchmark

The runner put memory text in prompts. Agents could inspect the code. They did not search Meko during the benchmark. The hidden check measured adherence to a convention. Search and replay costs were excluded, so these runs cannot establish end-to-end token savings. Saved files under `results/benchmark/` and `results/transfer/` are kept as written from those historical runs (for example, `results/benchmark/summary.md` retains its original header naming the former TypeScript report script).

[Round 1](../results/benchmark/summary.md) showed **no gain in rule following over ordinary Meko. Both scored 48/48**. Planted wrong or stale claims reached prompts on **5/8** tasks with ordinary Meko and **0/8** with ProofMemory. Gate only would have exposed **2/8** according to saved rankings. Round 1 had no gate-only agent runs. Without memory agents scored 43/48. All 144 runs finished and Git history was available.

Round 2 is incomplete. Only [20 of 37 saved runs](../results/benchmark/summary.md) finished, all Claude Code. We draw no conclusion.

[Round 3](../results/benchmark/round3-summary.md) tested all four conditions on five small synthetic tasks with planted conflicts. The results cannot establish how often these conflicts arise in practice.

The [protocol](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/round3.md) matched runs by task, agent and repeat only when all four conditions finished. All three matched wins for ProofMemory over the gate alone came from Claude Code on `retries`. Codex had no complete sets for either stale-rule task, `times` or `retries`.

| Followed the rule | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | --- | --- | --- | --- |
| Matched runs (primary) | 6/24 | 18/24 | 21/24 | 24/24 |
| All recorded runs (added after seeing the results) | 10/30 | 18/30 | 22/30 | 30/30 |

Of 120 recorded runs, 109 finished. In the other 11, Codex wrote no target file, six times with ordinary Meko and five with gate only. The 12 unfinished on 29 December were retried once on 2 January, and one finished. The second row counts each as a failure to follow the rule. The runner did not save what Codex said, so the reasons are unknown.

[Round 4](../results/benchmark/round4-summary.md) tested outdated rules only, on four new tasks, under a [protocol](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/round4.md) merged before the runs. In all recorded runs, the current rule was followed in 20/24 with no memory, **15/24 with ordinary Meko and 24/24 with ProofMemory**. Of ordinary Meko's 9 failures, 3 wrote the outdated convention and 6 wrote no file, all on `money`. The reasons were not saved; in a separate repeat, Codex stopped to ask which note to use and Claude used the current rule with a warning. Two of the four tasks showed no difference between ordinary Meko and ProofMemory. This round covers only the case ProofMemory targets.

### Retrieval measurement (1 January 2027)

On a synthetic test set written by AI models, requiring more than one plain word before local discovery adds a rule cut wrong rules from 4 to 0 on held-out queries and from 15 to 11 on harder ones, where right rules found fell from 25 to 24 of 25. No model was run. See [the measurement](../results/retrieval/2027-01-01.md).

## Limits

Documents in `mekoAnswer` can only appear in `unverifiedGuidance`. Fabricated TAP output with matching exit codes can earn a verified receipt without an assertion. The runner supports `node:test` and leaves network access open. Go tests under `test/parity` and `internal/` cover the attack cases, including this known limit. See the [threat model](https://github.com/loktrishal-05/proofmemory/blob/main/docs/threat-model.md).

## Try it offline

Use Git, Go 1.27+ (with `proofmemory` and `proofmemory-demo` installed, or use `go run ./cmd/...`), and Node.js 22.18 or newer (for `node:test` proofs) in a disposable clone. No credentials or third-party dependencies are needed. In PowerShell, replay a [saved answer](../results/transfer/meko-answer-1.json) unchanged.

```powershell
Get-Content -Raw results/transfer/meko-answer-1.json | proofmemory recall --meko-answer - --brief --explain --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096
```

Look for `source: "caller"` and `PM-573ada7cc5c867e5`. This replays a historical answer. Try the brief, gate, strict review, file map, worker handoff and invoice proof (`go run ./cmd/proofmemory-demo <subcommand>` works without installing).

```sh
proofmemory-demo brief
proofmemory-demo gate
proofmemory review --strict --base HEAD^ --head HEAD
proofmemory map showcase/src/api/invoices.js --ref HEAD
proofmemory-demo handoff
proofmemory counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

The gate demo deliberately corrupts a temporary receipt. The last command exits 3. Removing `error.code` trips the original assertion. Removing the message survives because the test never reads it. In [case O2](../evaluation/results.md), both test suites caught the missing message and review missed it.

Run `proofmemory-demo upgrade` (or `go run ./cmd/proofmemory-demo upgrade`) separately. It **rewrites the [saved report](../results/transfer/proof-upgrade.json)** in the clone. In the temporary shop, the original passed on both the broken and repaired invoice handler. The new test failed before repair and passed after it. The original caught **1/2** mutations and the replacement caught **2/2**. The replacement remained verified and unshared. This comparison covers just those two edits.

## Built on FlakeLedger

ProofMemory reuses the ledger, safe path, redaction and entropy files from [FlakeLedger](https://github.com/loktrishal-05/flakeledger) under Apache 2.0. [NOTICE](https://github.com/loktrishal-05/proofmemory/blob/main/NOTICE) lists the files and source commit.
