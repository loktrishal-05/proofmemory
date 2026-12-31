# ProofMemory — One Memory, Every Coding Agent

ContextCon · Challenge 1

**A decision can travel from Codex to Claude Code with a test the next agent can rerun.** Meko finds the decision. ProofMemory checks the saved test at the agent’s commit before returning the rule. In the [saved sessions](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md), the agents used each other’s rules in both directions.

[Demo](https://loktrishal-05.github.io/proofmemory/) · [HTML slides](https://loktrishal-05.github.io/proofmemory/slides.html) · [Repository](https://github.com/loktrishal-05/proofmemory)

## Problem

Which retry policy should a new payment client use? In our [saved Meko search](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/meko-order.json), three attempts ranked ahead of five. The [current policy](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/tasks.ts#L186-L206) required five. An agent starting a new session needs a way to check which decision still applies.

## From proposal to review

An agent submits a claim, a patch and a `node:test` test. ProofMemory checks that the test fails by assertion without the change and passes with it. A verified local receipt keeps the test source, verdict, evidence and patch hash. The [gate rejected a test-only proposal](../results/transfer/2-codex-submits-two-decisions.json) in the same session that proved the trimming rule.

| Question | What a judge can inspect |
| --- | --- |
| Which rule applies? | [Recall](../src/memory.ts) reruns suggested shared receipts at a commit. Failed assertions appear in `notTrueHere`. Errors and skips appear in `couldNotCheck` and leave the rule unknown. Missing IDs require a trusted ledger sync. |
| How much text returns? | [Context options](../src/context.ts) prioritize `--path` matches and allow up to five rules and five excerpts. `--brief` returns the commit and compact rules. `--max-bytes` counts claims, reasons and excerpts. `--max-response-bytes` caps complete minified recall JSON and fails if mandatory warnings and omissions cannot fit. Both measure UTF-8 bytes. Neither measures tokens. |
| Which files are related? | [Map](../src/map.ts) shows static relative imports, importers and direct test importers at a revision. Receipt statuses come from the current ledger without replay. Dynamic imports and aliases can be missed. |
| What did a worker change? | [`handoff create`](architecture.md#worker-handoffs) binds each task to a base, paths, criteria and receipt IDs. `handoff check` validates the digest, citations, outstanding work, candidate SHA and changed paths before reviewing each candidate. People still assess the written criteria and combined result. |
| What broke? | Offline review runs verified and shared tests, including ones a search missed. Only base passes run again. Check the count even on success. Missing named cases between passes trigger a nonblocking `coverageReduced` warning. |
| What does audit establish? | Offline checks cover hashes, event order, recomputable IDs and per-seed evidence. A rewritten chain can escape detection. |

## Agent setup

The [Claude Code and Codex plugins](../README.md#plugins-and-mcp) share one skill. Claude Code starts ProofMemory and loads Meko from `.mcp.json`. Meko requires sign-in. Codex installs only the skill and requires separate server registration. Other clients can copy the absolute stdio paths printed by `node src/cli.ts mcp-config`.

The [integration test](../test/integration.test.ts) runs all three commands from a relocated copy and exercises recall. Both clients exposed `recall_decisions`, `get_receipt` and `submit_decision` to a fake local model. A session with an installed plugin and a real model remains unverified.

## How it uses Meko

In [recorded sessions 3 and 4](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md), each agent signed in, saw the raw `knowledgebase_search` result and passed it to `recall_decisions` as `mekoAnswer`. The API-key path searches and filters inside ProofMemory. Only that route can return `approvedStandards`. Its live behavior remains unverified. Tests used a stand-in server. Caller documents appear as `unverifiedGuidance`. Neither kind of document has a proof.

MCP provides no share tool. A person should read the receipt, proof and proposed memory before promotion. Claude Code promoted both decisions before the owner read them, despite the initial records indicating prior confirmation. The owner accepted both on 28 December 2026. Both promotions count as `reported`. Only `confirmedBy: "meko"` means ProofMemory checked a promotion. [Hosted records](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/README.md) include a decision trace, an artifact and token usage.

Meko's self-learning check found weak matches for four questions a developer has before writing an endpoint. We added an earlier version of the [agent guide](https://github.com/loktrishal-05/proofmemory/blob/main/docs/agent-guide.md) to the knowledge base and replayed them: strong matches went from [none](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-before.json) to [three, with one partial](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-after.json). The guide targeted those questions, so the result cannot establish general search quality.

## Challenge objectives

1. **One datapack for team conventions.** The [architecture](https://github.com/loktrishal-05/proofmemory/blob/main/docs/architecture.md#how-meko-is-used) describes the shared standards and memory. [Session 3](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) returned the style guide, API rules and two decisions together. Claude credited those standards for the 400 status and the single `handler` export.
2. **Two connected agents.** [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) and [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) each searched under their own agent ID using the same datapack ID.
3. **Reuse across agents.** With repository instructions enabled, [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) applied Codex’s ID trimming rule to customers. [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) applied Claude Code’s structured error rule to invoices. Neither prompt specified those rules. Existing handlers also showed both patterns, so these sessions alone cannot isolate the effect of memory.
4. **Design through merge.** The [design decision](https://github.com/loktrishal-05/proofmemory/blob/main/showcase/docs/decisions/0001-no-framework.md) specifies plain handlers. In [session 4](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) Codex wrote the invoices endpoint and cited both receipts. The [pre-merge review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-invoices.json) re-tested both rules on that branch and found nothing broken. [PR #3](https://github.com/loktrishal-05/proofmemory/commit/4ef30a87c4a605453b08e6b7f6de608771ba4c4b) then merged it. The feature is small, and the design decision was written before it. A [separate review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-bad-branch.json) caught a branch that broke both rules.

## Results

### Shop evaluation

On this small shop, **protected CI caught 5/6 regressions, ProofMemory review 3/6 and branch tests 2/6**. Review caught nothing protected CI missed. Protected CI ran the base test suite on branch code. ProofMemory adds a way to carry a decision and its test to another agent at recall. [Protocol](https://github.com/loktrishal-05/proofmemory/blob/main/evaluation/README.md) · [Results by case](https://github.com/loktrishal-05/proofmemory/blob/main/evaluation/results.md)

### Agent benchmark

The runner put memory text in prompts. Agents could inspect the code. They did not search Meko during the benchmark. The hidden check measured adherence to a convention. Search and replay costs were excluded, so these runs cannot establish end-to-end token savings.

[Round 1](../results/benchmark/summary.md) showed **no gain in rule following over ordinary Meko. Both scored 48/48**. Planted wrong or stale claims reached prompts on **5/8** tasks with ordinary Meko and **0/8** with ProofMemory. Gate only would have exposed **2/8** according to saved rankings. Round 1 had no gate-only agent runs. Without memory agents scored 43/48. All 144 runs finished and Git history was available.

Round 2 is incomplete. Only 20 of 48 planned runs finished, all Claude Code. We draw no conclusion.

[Round 3](../results/benchmark/round3-summary.md) tested all four conditions on five small synthetic tasks with planted conflicts. The results cannot establish how often these conflicts arise in practice.

The [protocol](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/round3.md) matched runs by task, agent and repeat only when all four conditions finished. All three matched wins for ProofMemory over the gate alone came from Claude Code on `retries`. Codex had no complete sets for either stale-rule task, `times` or `retries`.

| Followed the rule | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | --- | --- | --- | --- |
| Matched runs (primary) | 6/24 | 18/24 | 21/24 | 24/24 |
| All recorded runs (added after seeing the results) | 10/30 | 18/30 | 21/30 | 30/30 |

Of 120 recorded runs, 108 finished. In the other 12, Codex wrote no target file, six times with ordinary Meko and six with gate only. The second row counts each as a failure to follow the rule. The runner did not save what Codex said, so the reasons are unknown.

## Limits

[Adversarial tests](https://github.com/loktrishal-05/proofmemory/blob/main/test/adversarial.test.ts) show that documents in `mekoAnswer` can only appear in `unverifiedGuidance`. Fabricated TAP output with matching exit codes can earn a verified receipt without an assertion. The runner supports `node:test` and leaves network access open. See the [threat model](https://github.com/loktrishal-05/proofmemory/blob/main/docs/threat-model.md).

## Try it offline

Use Git and Node.js 22.18 or newer in a disposable clone. No credentials or package installation are needed. In PowerShell, replay a [saved answer](../results/transfer/meko-answer-1.json) unchanged.

```powershell
Get-Content -Raw results/transfer/meko-answer-1.json | node src/cli.ts recall --meko-answer - --brief --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096
```

Look for `source: "caller"` and `PM-573ada7cc5c867e5`. This replays a historical answer. The commands below exercise the gate, file map, two scripted workers and the invoice proof.

```sh
npm run demo
node src/cli.ts map showcase/src/api/invoices.js --ref HEAD
node demo/handoff.ts
node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

The first demo deliberately corrupts a temporary receipt. The last command exits 3. Removing `error.code` trips the original assertion. Removing the message survives because the test never reads it. In [case O2](../evaluation/results.md), both test suites caught the missing message and review missed it.

Run `node demo/proof-upgrade.ts` separately. It **rewrites the [saved report](../results/transfer/proof-upgrade.json)** in the clone. In the temporary shop, the original passed on both the broken and repaired invoice handler. The new test failed before repair and passed after it. The original caught **1/2** mutations and the replacement caught **2/2**. The replacement remained verified and unshared. This comparison covers just those two edits.

## Built on FlakeLedger

ProofMemory reuses the ledger, safe path, redaction and entropy files from [FlakeLedger](https://github.com/loktrishal-05/flakeledger) under Apache 2.0. [NOTICE](https://github.com/loktrishal-05/proofmemory/blob/main/NOTICE) lists the files and source commit.
