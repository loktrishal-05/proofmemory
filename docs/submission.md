# ProofMemory — One Memory, Every Coding Agent

ContextCon · Challenge 1

**ProofMemory can stop a commit that breaks a proven rule.** A memory tool can remind an agent to trim IDs. If the agent removes that step, the ProofMemory pre-commit hook runs the saved test and blocks the commit. A developer can skip it with `git commit --no-verify`.

**Video** [PASTE VIDEO LINK HERE]

**Demo** https://loktrishal-05.github.io/proofmemory/

[Repository](https://github.com/loktrishal-05/proofmemory) · [Slides (PDF)](https://github.com/loktrishal-05/proofmemory/blob/main/docs/slides.pdf)

## Problem

Which retry policy should a new payment client use? In our [saved Meko search](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/meko-order.json), three attempts ranked ahead of five. The [current policy](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/tasks.ts#L186-L206) required five. An agent starting a new session needs a way to check which decision still applies.

## What it does

An agent submits a claim, a patch and a `node:test` test. ProofMemory runs the test in clean checkouts. Verification requires an assertion failure without the change and a pass with it. A local receipt keeps the test, verdict and evidence for a verified rule.

The hook checks verified and shared rules offline at `HEAD`. It reruns the passing tests on the staged snapshot, ignoring unstaged edits. A failure, skipped case or test error on that second run blocks the commit and names the receipt. Branch review makes the same comparison between two commits. Keep it in CI because the hook is optional.

## How it uses Meko

Claude Code and Codex each signed in to hosted Meko through MCP. Both opened conversations and searched the same project datapack. Its knowledge base holds a style guide, API rules and an architecture decision record. Recall lists these as approved standards separately from tested decisions.

In the [intended workflow](https://github.com/loktrishal-05/proofmemory/blob/main/docs/architecture.md), a person reads the verified receipt and test before sharing. `memory_add` puts the decision in agent memory and `memory_promote` makes it available in collective memory. Unverified candidates stay local because one user’s agents can see each other’s private memories.

[AGENTS.md](https://github.com/loktrishal-05/proofmemory/blob/main/AGENTS.md) tells agents to call `recall_decisions` with `query` first. With an API key and datapack ID, ProofMemory searches Meko itself. The agent never sees raw memories on this path. We tested it only against a stand-in server. Without a key, the agent calls `knowledgebase_search`, reads the raw answer and passes it all as `mekoAnswer`. The saved sessions used agent sign-in.

Meko selects relevant receipts. The ledger supplies their wording and tests. Recall checks the suggested shared receipts at the requested commit. Failed assertions go in `notTrueHere`. Errors and skipped cases go in `couldNotCheck` with a reason. Those rules are unknown. Recall returns up to five passing rules and five approved standards. `omitted` lists extra passing receipt IDs and reasons. `omittedStandards` counts extra standards.

Decision traces record why a decision was accepted. Artifacts hold receipts or review results.

Meko's self-learning check found weak matches for four questions a developer has before writing an endpoint. We added a short [agent guide](https://github.com/loktrishal-05/proofmemory/blob/main/docs/agent-guide.md) to the knowledge base and replayed them: strong matches went from [none](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-before.json) to [three, with one partial](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-after.json). The guide was written to answer those questions, so this shows the loop works, not how good search is in general.

Two separate datapacks hold the benchmark, so planted wrong claims never mix with project memory. The [saved search rankings](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/meko-order.json) keep the order hosted Meko returned for each task.

In the [recorded sessions](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md), Claude Code promoted both rules before the owner read them. The initial records incorrectly indicate prior human confirmation. The owner reviewed and accepted both on 28 December 2026.

## Challenge objectives

1. **One datapack for team conventions.** The [architecture](https://github.com/loktrishal-05/proofmemory/blob/main/docs/architecture.md#how-meko-is-used) describes the shared standards and memory. [Session 3](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) returned the style guide, API rules and two decisions together. Claude credited those standards for the 400 status and the single `handler` export.
2. **Two connected agents.** [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) and [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) each searched under their own agent ID using the same datapack ID.
3. **Automatic reuse across agents.** With repository instructions enabled, [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) applied Codex’s ID trimming rule to customers. [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) applied Claude Code’s structured error rule to invoices. Neither prompt specified those rules. Existing handlers also showed both patterns, so these sessions alone cannot isolate the effect of memory.
4. **Design through merge.** The [design decision](https://github.com/loktrishal-05/proofmemory/blob/main/showcase/docs/decisions/0001-no-framework.md) specifies plain handlers. In [session 4](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) Codex wrote the invoices endpoint and cited both receipts. The [pre-merge review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-invoices.json) re-tested both rules on that branch and found nothing broken. [PR #3](https://github.com/loktrishal-05/proofmemory/commit/4ef30a87c4a605453b08e6b7f6de608771ba4c4b) then merged it. The feature is small, and the design decision was written before it. A [separate review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-bad-branch.json) caught a branch that broke both rules.

## Results

[Benchmark](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/summary.md) · Five of the original eight small synthetic tasks contained a planted wrong or outdated claim. Bad claims reached prompts in **5 of 8** tasks with ordinary Meko and **0 of 8** with ProofMemory. The saved search rankings show that the gate alone would have let bad claims through on **2 of 8** tasks.

All 144 round 1 runs finished, 50 of them on a retry after Codex reached its usage limit. Agents followed the current rule in **48/48** runs with ordinary Meko, **48/48** with ProofMemory and **43/48** without memory. We measured no gain in rule-following over ordinary Meko. Agents could read the Git history, where the decided changes come last.

[Round 3](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/round3-summary.md) tested all four conditions on five small synthetic tasks with planted conflicts. The runner put memory text in the prompt. The gate alone let two outdated rules through. ProofMemory re-tested them at recall and excluded both.

The [protocol](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/round3.md) matched runs by task, agent and repeat only when all four conditions finished. All three matched wins for ProofMemory over the gate alone came from Claude on `retries`.

| Followed the rule | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | --- | --- | --- | --- |
| Matched runs (primary) | 6/24 | 18/24 | 21/24 | 24/24 |
| All recorded runs (added after seeing the results) | 10/30 | 18/30 | 21/30 | 30/30 |

Of 120 recorded runs, 108 finished. In the other 12, Codex wrote no target file, six times with ordinary Meko and six with gate only. The second row counts each as a failure to follow the rule. The runner did not save what Codex said, so the reasons are unknown.

Round 2 is incomplete. No Codex runs finished. The results cover Claude only, so we draw no conclusion. Of 48 planned runs, 37 were saved and 20 finished. We matched runs by task, agent and repeat across all three conditions. Claude followed the rule in **2/4** matched runs without memory, **4/4** with ordinary Meko and **4/4** with ProofMemory.

## Limits

The benchmark runner inserted search results into prompts. Ordinary Meko shared every claim unchecked. The experiment measures exposure to planted errors, not their frequency in real projects.

A receipt proves only what its test checks. For example, `PM-573ada7cc5c867e5` checks `error.code` for a missing id, but not `message` or other errors. ProofMemory cannot confirm that standards text passed in by an agent came from Meko. An agent with its own Meko access can write there without the gate, but recall ignores memories without a shared receipt.

Only `node:test` projects are supported. Hostile tests can fake output and network access remains open. Use trusted repositories. Agent sign-in worked against hosted Meko. The API key path was tested against a stand-in server.

## Try it in a fresh clone

With Git and Node.js 22.18 or newer, run the following commands. The demo uses a temporary repository and needs no Meko account.

```sh
git clone https://github.com/loktrishal-05/proofmemory
cd proofmemory
npm test
npm run demo
```

Run these from the clone root. They need no Meko account.

```sh
node src/cli.ts review --staged
node src/cli.ts hook install
node src/cli.ts doctor --rules
```

The first command checks the staged snapshot once. The second installs the guard for future commits. If a pre-commit hook exists, it prints the line to add by hand. The third checks `HEAD`, or another commit with `--ref REF`. For broken rules it prints steps to revoke the receipt and submit a replacement with the same `ruleKey`. It leaves the ledger unchanged.

## Built on FlakeLedger

ProofMemory reuses the ledger, safe path, redaction and entropy files from [FlakeLedger](https://github.com/loktrishal-05/flakeledger) under Apache 2.0. [NOTICE](https://github.com/loktrishal-05/proofmemory/blob/main/NOTICE) lists the files and source commit.
