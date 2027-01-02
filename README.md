<div align="center">

<img src="docs/img/banner.svg" alt="ProofMemory — Share a decision. Rerun its test at recall." width="100%">

[![CI](https://github.com/loktrishal-05/proofmemory/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/loktrishal-05/proofmemory/actions/workflows/test.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Go ≥1.27](https://img.shields.io/badge/go-%E2%89%A51.27-00ADD8)](go.mod)

**[Demo page](https://loktrishal-05.github.io/proofmemory/)** · **[Slides](https://loktrishal-05.github.io/proofmemory/slides.html)** · **[Install](#install)** · **[Reference](docs/reference.md)** · **[Limits](#limits)**

</div>

Claude Code and Codex share team decisions through [Meko](https://mcp.mekodata.ai/mcp). Each rule carries a test, and the test runs again before an agent gets the rule. Built for ContextCon, Challenge 1.

## The problem

Shared memory keeps old rules. In a saved Meko search, the replaced rule "3 retry attempts" ranked above the current rule "5 attempts" ([saved ranking](results/benchmark/meko-order.json)). An agent that trusts the first hit could write the old behaviour.

## How it works

```mermaid
flowchart LR
    A[Agent proposes<br/>rule + test] --> G{Gate: test fails without the change,<br/>passes with it and runs the changed code}
    G -->|no| X[Rejected]
    G -->|yes| P[A person publishes it to Meko]
    P --> S[Next agent searches Meko]
    S --> R{ProofMemory reruns the test<br/>at this commit}
    R -->|passes| U[Agent follows and cites the rule]
    R -->|fails| D[Held back, with the reason]
```

The gate rejects a proof that never runs a changed JavaScript file, or that adds a constant assertion such as `assert.ok(true)`.

Meko does the search and the sharing. A local, hash-chained ledger in the repository holds each receipt and its test, so what Meko returns is only a pointer that has to prove itself. After a direct search, recall can also add closely matching shared rules from the ledger that Meko missed; they are tested the same way.

## Results

Round 4: four small planted tasks, each with a rule that was proven and then replaced. [Protocol](benchmark/round4.md) merged before the runs, [full report](results/benchmark/round4-summary.md).

| All recorded runs | No memory | Ordinary Meko | Meko + ProofMemory |
| --- | ---: | ---: | ---: |
| Followed the current rule | `20/24` | `15/24` | `24/24` |
| Wrote a file with the old rule | `4` | `3` | `0` |
| Wrote no file | `0` | `6` | `0` |

The [same 72 runs repeated on the hardened release](results/benchmark/round4-repeat-summary.md), with unchanged prompts, gave no memory `22/24`, ordinary Meko `14/24` and ProofMemory `24/24`. In the repeat, no memory also did better than ordinary Meko.

Read it with these in mind:

- It tests only the case ProofMemory targets, and two of the four tasks showed no difference.
- In the initial round 4 run, all six "no file" outcomes were ordinary Meko runs on the money task. The agent may have stopped to ask which note to use.
- Memory text was put in the prompt; agents did not search Meko during the benchmark.
- In round 1, where agents could read Git history, both scored `48/48`: **no gain over ordinary Meko in rule-following**. Planted wrong or outdated claims reached prompts on `5/8` tasks with ordinary Meko and `0/8` with ProofMemory.

In a [separate shop test](evaluation/results.md), protected CI caught `5/6` regressions and ProofMemory review `3/6`. Keep your CI. ProofMemory's job is to carry a rule and its test to the next agent.

## Install

Needs Git 2.31+, Go 1.27+ and Node.js 22.18+ (for the proof tests).

```sh
git clone https://github.com/loktrishal-05/proofmemory
cd proofmemory
go install ./cmd/proofmemory
```

Put Go's bin directory (`bin` inside `go env GOPATH`) on `PATH`. Then try it offline, no Meko account needed:

```sh
go run ./cmd/proofmemory-demo gate    # admit one rule, reject another, on a temporary repository
proofmemory audit                     # check this repository's ledger
proofmemory doctor --rules --ref HEAD # rerun the shared rules
```

To search Meko directly, create a Meko account and API key, note your datapack ID, and put both in `.env` in the repository you work in (see [`.env.example`](.env.example); keep `.env` out of Git). Without a key, sign your agent in to Meko and it passes the search answer to `proofmemory recall`.

## Plugin setup

From the clone, for Claude Code:

```sh
claude plugin marketplace add ./
claude plugin install proofmemory@proofmemory-local
```

For Codex:

```sh
codex plugin marketplace add .
codex plugin add proofmemory@proofmemory-local
codex mcp add proofmemory -- proofmemory mcp
```

Other MCP clients: `proofmemory mcp-config` prints the entry. [Details](docs/reference.md#plugin-setup).

## What else is in the box

A shared task brief for handoffs and compaction, `resume`, PR review against shared rules, counterexample patches to test how strong a proof is, and split-work handoffs. See the [reference](docs/reference.md).

## Security

| Risk | Defence |
| --- | --- |
| A proof sends data out | No network on macOS, Node 25+, and Linux where `unshare` works |
| A proof reads your files | Node read access to its own checkout only; tracked symlinks are refused |
| A checkout runs your Git filters | Global, system and repository filter drivers are off |
| Someone else's proofs or shares in a ledger | Set `PROOFMEMORY_PUB`: only what you signed runs or counts as shared |
| Secrets in logs or the ledger | Redaction, and the Meko key is scrubbed from errors |
| Cut-off or crashed test runs | Never count as evidence |

These came from a review on 2 January 2027. Report a problem through [SECURITY.md](SECURITY.md).

## Limits

- **The gate trusts the test report.** A determined author can still fake it, so a person should read the proof before sharing. The first two shared rules were published before anyone did, and accepted later.
- **No full OS sandbox.** The network stays open on Windows below Node 25 and wherever `unshare` is unavailable. Signing is off unless you set a key. Run proofs only from repositories you trust.
- **A proof can be partial.** It can load a changed file without asserting anything about it. Our first error rule never checked `error.message`. We [replaced it](results/publish/2027-01-02.json) on 2 January; the new proof still calls each handler only with a missing ID.
- **Recall tests commits.** Uncommitted changes in your tree are not tested.
- **Scope:** dependency-free `node:test` proofs only.
- **Live runs:** one publication with `proofmemory share` and one API-key recall ([record](results/publish/2027-01-02.json)), plus [agent sessions and plugin installs](results/plugin/README.md) with agent sign-in.

[All limits](docs/reference.md#limits) · [Threat model](docs/threat-model.md) · [Architecture](docs/architecture.md)

## License

Apache 2.0. Files reused from FlakeLedger are listed in [`NOTICE`](NOTICE).
