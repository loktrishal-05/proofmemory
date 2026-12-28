# ProofMemory — One Memory, Every Coding Agent

ContextCon · Challenge 1

Claude Code and Codex share decisions through Meko, and ProofMemory reruns each decision’s test before recommending it at the current commit.

**Video** [PASTE VIDEO LINK HERE]

**Demo** https://loktrishal-05.github.io/proofmemory/

[Repository](https://github.com/loktrishal-05/proofmemory) · [Slides (PDF)](https://github.com/loktrishal-05/proofmemory/blob/main/docs/slides.pdf)

## Problem

Which retry policy should a new payment client use? In our [saved Meko search](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/meko-order.json), three attempts ranked ahead of five. The [current policy](https://github.com/loktrishal-05/proofmemory/blob/main/benchmark/tasks.ts#L186-L206) required five. An agent starting a new session needs a way to check which decision still applies.

## What it does

An agent submits a claim, a patch and a `node:test` test. ProofMemory runs the test in clean checkouts. Verification requires failure without the change and success with it. A local receipt keeps the verdict and evidence. Recall reruns the saved test at the current commit and separates outdated rules. Branch review uses the same test and names the receipt a change breaks.

## How it uses Meko

Claude Code and Codex each signed in to hosted Meko through MCP. Both opened conversations and searched the same project datapack. Its knowledge base holds a style guide, API rules and an architecture decision record. Recall lists these as approved standards separately from tested decisions.

In the [intended workflow](https://github.com/loktrishal-05/proofmemory/blob/main/docs/architecture.md), a person reads the verified receipt and test before sharing. `memory_add` puts the decision in agent memory and `memory_promote` makes it available in collective memory. Unverified candidates stay local because one user’s agents can see each other’s private memories.

Each agent passes the full hybrid search response from `knowledgebase_search` to `recall_decisions`. Meko selects relevant receipts. The ledger supplies their wording and tests. Decision traces record why a decision was accepted. Artifacts hold receipts or review results.

Meko's self-learning check found weak matches for four questions a developer has before writing an endpoint. We added a short [agent guide](https://github.com/loktrishal-05/proofmemory/blob/main/docs/agent-guide.md) to the knowledge base and replayed them: strong matches went from [none](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-before.json) to [three, with one partial](https://github.com/loktrishal-05/proofmemory/blob/main/results/meko/self-learning-after.json). The guide was written to answer those questions, so this shows the loop works, not how good search is in general.

Two separate datapacks hold the benchmark, so planted wrong claims never mix with project memory. The [saved search rankings](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/meko-order.json) keep the order hosted Meko returned for each task.

In the [recorded sessions](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/README.md), Claude Code promoted both rules before the owner read them. The initial records incorrectly indicate prior human confirmation. The owner reviewed and accepted both on 28 December 2026.

## Challenge objectives

1. **One datapack for team conventions.** The [architecture](https://github.com/loktrishal-05/proofmemory/blob/main/docs/architecture.md#how-meko-is-used) describes the shared standards and memory. [Session 3](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) returned the style guide, API rules and two decisions together. Claude credited those standards for the 400 status and the single `handler` export.
2. **Two connected agents.** [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) and [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) each searched under their own agent ID using the same datapack ID.
3. **Automatic reuse across agents.** With repository instructions enabled, [Claude Code](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/3-claude-uses-codex-rule.json) applied Codex’s ID trimming rule to customers. [Codex](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) applied Claude Code’s structured error rule to invoices. Neither prompt specified those rules. Existing handlers also showed both patterns, so these sessions alone cannot isolate the effect of memory.
4. **Design through merge.** The [design decision](https://github.com/loktrishal-05/proofmemory/blob/main/showcase/docs/decisions/0001-no-framework.md) specifies plain handlers. In [session 4](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/4-codex-searches-meko-itself.json) Codex wrote the invoices endpoint and cited both receipts. The [pre-merge review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-invoices.json) re-tested both rules on that branch and found nothing broken. [PR #3](https://github.com/loktrishal-05/proofmemory/commit/4ef30a87c4a605453b08e6b7f6de608771ba4c4b) then merged it. The feature is small, and the design decision was written before it. A [separate review](https://github.com/loktrishal-05/proofmemory/blob/main/results/transfer/review-of-bad-branch.json) caught a branch that broke both rules.

## Results

[Benchmark](https://github.com/loktrishal-05/proofmemory/blob/main/results/benchmark/summary.md) · Five of eight small synthetic tasks contained a planted wrong or outdated claim. Bad claims reached prompts in **5 of 8** tasks with ordinary Meko and **0 of 8** with ProofMemory. The saved search rankings show that **2 of 8** would have reached prompts with the gate alone. We did not run agents in that condition.

All 144 round 1 runs finished, 50 of them on a retry after Codex reached its usage limit. Agents followed the current rule in **48/48** runs with ordinary Meko, **48/48** with ProofMemory and **43/48** without memory. We measured no gain in rule-following over ordinary Meko. Agents could read the Git history, where the decided changes come last.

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

## Built on FlakeLedger

ProofMemory reuses the ledger, safe path, redaction and entropy files from [FlakeLedger](https://github.com/loktrishal-05/flakeledger) under Apache 2.0. [NOTICE](https://github.com/loktrishal-05/proofmemory/blob/main/NOTICE) lists the files and source commit.
