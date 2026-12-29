# ProofMemory — One Memory, Every Coding Agent

ContextCon · Challenge 1

**A decision can travel from Codex to Claude Code with a test the next agent can rerun.** Meko finds the decision. ProofMemory checks the saved test at the agent’s commit before returning the rule. In the [saved sessions](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md), the agents used each other’s rules in both directions.

[Demo](https://loktrishal-05.github.io/proofmemory/) · [HTML slides](https://loktrishal-05.github.io/proofmemory/slides.html) · [Repository](https://github.com/loktrishal-05/proofmemory)

## Problem

Which retry policy should a new payment client use? In our [saved Meko search](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/meko-order.json), three attempts ranked ahead of five. The [current policy](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/tasks.ts#L186-L206) required five. An agent starting a new session needs a way to check which decision still applies.

## What it does

An agent submits a claim, a patch and a `node:test` test. ProofMemory runs the test in clean checkouts. Verification requires an assertion failure without the change and a pass with it. A local receipt keeps the test, verdict and evidence for a verified rule.

| Step | What a judge can check |
| --- | --- |
| Recall | Up to five passing rules and five standards. `--path` prioritizes matches. `--max-bytes` budgets UTF-8 claims, reasons and standards together. Failed assertions (`notTrueHere`) and unknowns (`couldNotCheck`) show only ID, rule key and reason for withholding. |
| Review | Both the optional hook and branch review report `elapsedMs`. Only base passes run again. Base errors and skips go in `couldNotCheck` and cause exit 5 if none reach the second check. A failure, error or skip there exits 3. Missing named cases between passes trigger a nonblocking `coverageReduced` warning. |
| Replacement | A verified replacement records both tests on base and patched code in `evidence.replacement`. The comparison informs human review without changing the verdict. |
| Audit | Offline checks cover the hash chain, transitions, recomputable receipt IDs and per-seed evidence. |

## How it uses Meko

The [recorded sessions](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md) used agent sign-in. Each agent saw the raw `knowledgebase_search` result and passed it to `recall_decisions` as `mekoAnswer`. The API-key path searches and filters inside ProofMemory. We tested it only against a stand-in server.

A person should read the test before promotion. Claude Code promoted both decisions before the owner read them, despite the initial records indicating prior confirmation. The owner accepted both on 28 December 2026. [Hosted records](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/README.md) include a decision trace, an artifact and token usage.

Meko's self-learning check found weak matches for four questions a developer has before writing an endpoint. We added a short [agent guide](https://github.com/loktrishal-05/proofmemory/blob/main/docs/agent-guide.md) to the knowledge base and replayed them: strong matches went from [none](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-before.json) to [three, with one partial](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-after.json). The guide targeted those questions, so the result cannot establish general search quality.

## Challenge objectives

1. **One datapack for team conventions.** The [architecture](https://github.com/loktrishal-05/proofmemory/blob/main/docs/architecture.md#how-meko-is-used) describes the shared standards and memory. [Session 3](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) returned the style guide, API rules and two decisions together. Claude credited those standards for the 400 status and the single `handler` export.
2. **Two connected agents.** [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) and [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) each searched under their own agent ID using the same datapack ID.
3. **Automatic reuse across agents.** With repository instructions enabled, [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) applied Codex’s ID trimming rule to customers. [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) applied Claude Code’s structured error rule to invoices. Neither prompt specified those rules. Existing handlers also showed both patterns, so these sessions alone cannot isolate the effect of memory.
4. **Design through merge.** The [design decision](https://github.com/loktrishal-05/proofmemory/blob/main/showcase/docs/decisions/0001-no-framework.md) specifies plain handlers. In [session 4](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) Codex wrote the invoices endpoint and cited both receipts. The [pre-merge review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-invoices.json) re-tested both rules on that branch and found nothing broken. [PR #3](https://github.com/loktrishal-05/proofmemory/commit/4ef30a87c4a605453b08e6b7f6de608771ba4c4b) then merged it. The feature is small, and the design decision was written before it. A [separate review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-bad-branch.json) caught a branch that broke both rules.

## Results

### Shop evaluation

On this small shop, **branch tests caught 2 of 6 regressions, protected CI caught 5 and ProofMemory review caught 3**. Review caught nothing protected CI missed. Protected CI ran the base test suite on branch code. ProofMemory adds a way to carry a decision and its test to another agent at recall. [Protocol](https://github.com/loktrishal-05/proofmemory/blob/main/evaluation/README.md) · [Results by case](https://github.com/loktrishal-05/proofmemory/blob/main/evaluation/results.md)

### Agent benchmark

The runner put memory text in prompts. Ordinary Meko shared every claim unchecked.

[Benchmark](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/summary.md) · Five of the original eight small synthetic tasks contained a planted wrong or outdated claim. Bad claims reached prompts in **5 of 8** tasks with ordinary Meko and **0 of 8** with ProofMemory. The saved search rankings show that the gate alone would have let bad claims through on **2 of 8** tasks.

All 144 round 1 runs finished. Agents followed the current rule in **48/48** runs with ordinary Meko, **48/48** with ProofMemory and **43/48** without memory. We measured no gain in rule-following over ordinary Meko. Agents could read the Git history, where the decided changes come last.

[Round 3](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/round3-summary.md) tested all four conditions on five small synthetic tasks with planted conflicts. The gate alone let two outdated rules through. ProofMemory re-tested them at recall and excluded both.

The [protocol](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/round3.md) matched runs by task, agent and repeat only when all four conditions finished. All three matched wins for ProofMemory over the gate alone came from Claude on `retries`.

| Followed the rule | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | --- | --- | --- | --- |
| Matched runs (primary) | 6/24 | 18/24 | 21/24 | 24/24 |
| All recorded runs (added after seeing the results) | 10/30 | 18/30 | 21/30 | 30/30 |

Of 120 recorded runs, 108 finished. In the other 12, Codex wrote no target file, six times with ordinary Meko and six with gate only. The second row counts each as a failure to follow the rule. The runner did not save what Codex said, so the reasons are unknown.

Round 2 is incomplete. Only 20 of 48 planned runs finished, all Claude. We draw no conclusion.

## Limits

[Adversarial tests](https://github.com/loktrishal-05/proofmemory/blob/main/test/adversarial.test.ts) show two attacks that succeed. A forged document in `mekoAnswer` appears in `approvedStandards`. Fabricated TAP output with matching exit codes can earn a verified receipt without an assertion. The runner supports `node:test` and leaves network access open. See the [threat model](https://github.com/loktrishal-05/proofmemory/blob/main/docs/threat-model.md).

## Try it offline

In a fresh clone with Git and Node.js 22.18 or newer, run the demo and try two [invoice patches](https://github.com/loktrishal-05/proofmemory/blob/main/showcase/counterexamples/).

```sh
npm run demo
node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

Receipt `PM-573ada7cc5c867e5` checks that `error.code` is a string for a missing ID. It never checks `error.message`. Expect `caught` for the code patch and `survived` for the message patch (exit 3). In evaluation case O2, both test suites caught the missing message and review missed it.

## Built on FlakeLedger

ProofMemory reuses the ledger, safe path, redaction and entropy files from [FlakeLedger](https://github.com/loktrishal-05/flakeledger) under Apache 2.0. [NOTICE](https://github.com/loktrishal-05/proofmemory/blob/main/NOTICE) lists the files and source commit.
