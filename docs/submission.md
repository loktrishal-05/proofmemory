# ProofMemory: shared agent memory that proves itself

ContextCon · Challenge 1

Claude Code and Codex share team decisions through Meko. Each rule carries a test, and the test runs again before an agent gets the rule.

[Demo page](https://loktrishal-05.github.io/proofmemory/) · [Slides](https://loktrishal-05.github.io/proofmemory/slides.html) · [Repository](https://github.com/loktrishal-05/proofmemory)

## Problem

Shared memory keeps old rules. In a [saved Meko search](../results/benchmark/meko-order.json), the replaced rule "3 retry attempts" ranked above the current rule "5 attempts". An agent that trusts the first hit could write the old behaviour.

## What it does

1. An agent proposes a rule with a patch and a `node:test` test.
2. The gate admits it only if the test fails without the change and passes with it. A [test-only proposal was rejected](../results/transfer/2-codex-submits-two-decisions.json).
3. A person publishes it to Meko.
4. The next agent searches Meko. ProofMemory reruns the saved test at that agent's commit and returns only rules that still hold. Failed and unchecked rules are reported with the reason.

## How it uses Meko

- **One datapack** holds the shared memories, the project guide and style documents.
- **Two agents**, [Claude Code](../results/transfer/3-claude-uses-codex-rule.json) and [Codex](../results/transfer/4-codex-searches-meko-itself.json), each signed in, searched it and cited both rules by receipt ID.
- **A decision trace, a review artifact and token usage** are recorded ([hosted records](../results/meko/README.md)).
- **Self-learning:** after we added a guide written for four questions, Meko's check moved from [0 high matches](../results/meko/self-learning-before.json) to [3](../results/meko/self-learning-after.json). This says nothing about general search quality.

## Rules moving between agents

Claude Code applied a trimming rule that Codex proved, and Codex applied an error rule that Claude Code proved, without either prompt naming the rule ([saved sessions](../results/transfer/README.md)). Existing handlers already showed both styles, so these sessions show the path works, not that memory changed the code. A [review of a deliberately bad branch](../results/transfer/review-of-bad-branch.json) caught both rules broken.

## Results

[Round 4](../results/benchmark/round4-summary.md): four small planted tasks, each with a proven rule that was then replaced, [protocol](../benchmark/round4.md) merged before the runs.

| All recorded runs | No memory | Ordinary Meko | Meko + ProofMemory |
| --- | --- | --- | --- |
| Followed the current rule | 20/24 | 15/24 | 24/24 |

The [same 72 runs repeated on the hardened release](../results/benchmark/round4-repeat-summary.md), with unchanged prompts, gave no memory 22/24, ordinary Meko 14/24 and ProofMemory 24/24. 

In the first run, ordinary Meko missed 9 times: 3 wrote the old rule and 6 wrote no file, all on one task. Two of the four tasks showed no difference. Memory text was put in the prompt. This round covers only the case ProofMemory targets.

Other results, including the ones that do not favour us:

- [Round 1](../results/benchmark/summary.md), with Git history available: **no gain over ordinary Meko in rule-following, both 48/48**. Planted wrong or outdated claims reached prompts on 5/8 tasks with ordinary Meko and 0/8 with ProofMemory.
- [Round 3](../results/benchmark/round3-summary.md), matched runs: no memory 6/24, ordinary Meko 18/24, gate only 21/24, ProofMemory 24/24.
- [Shop test](../evaluation/results.md): protected CI caught 5/6 regressions, ProofMemory review 3/6. ProofMemory does not replace CI.

## Limits

- The gate trusts the test report. A proof that fakes its report can still get through, so a person reads it before publishing.
- No operating system sandbox, and the network stays open.
- Dependency-free `node:test` proofs only.
- The first two shared rules were written through agent sign-in, and Claude Code published them before the owner read them (accepted on 28 December 2026).

## Published with the product

Our first error rule's proof never checked `error.message`. On 2 January the owner replaced it with a stronger one using `proofmemory share`: Meko confirmed the promotion, and an API-key recall then returned the new rule and not the old one ([record](../results/publish/2027-01-02.json)). [Sessions the same day](../results/plugin/README.md), including installs of both plugins, used agent sign-in.

## Try it offline

Needs Git 2.31+, Go 1.27+ and Node.js 22.18+.

```sh
go install ./cmd/proofmemory    # then put "bin" inside `go env GOPATH` on PATH
go run ./cmd/proofmemory-demo gate
proofmemory audit
```

More in the [README](../README.md) and [reference](reference.md).

## Built on FlakeLedger

The ledger, safe path, redaction and entropy code come from [FlakeLedger](https://github.com/loktrishal-05/flakeledger) under Apache 2.0, listed in [NOTICE](../NOTICE).
