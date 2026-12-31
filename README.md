<div align="center">

<img src="docs/img/banner.svg" alt="ProofMemory — Share a decision. Rerun its test at recall." width="100%">

<br>

[![CI](https://github.com/loktrishal-05/proofmemory/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/loktrishal-05/proofmemory/actions/workflows/test.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Node.js ≥22.18](https://img.shields.io/badge/node-%E2%89%A522.18-339933)](package.json)

**[Quick start](#install-and-quick-start)** · **[Agent setup](#plugins-and-mcp)** · **[Design](#system-design)** · **[Commands](#usage-and-command-reference)** · **[Benchmark](#benchmark)** · **[Real runs](#proof-from-real-runs)**

</div>

**ProofMemory lets one coding agent check another agent’s decision before writing code.** Meko finds relevant decisions in the team’s shared datapack. ProofMemory takes the test from a local receipt, reruns it at the requested Git commit and returns the passing rule with an ID the agent can cite.

<div align="center">

**ContextCon · Challenge 1 · One Memory, Every Coding Agent**

[Demo page](https://loktrishal-05.github.io/proofmemory/) · [Slides](docs/slides.pdf) · [Submission](docs/submission.md) · [Saved Claude Code and Codex sessions](results/transfer/README.md)

</div>

## The problem

Should a payment client try **three times or five**? In a [saved Meko search](results/benchmark/meko-order.json), the three-attempt rule ranked first. It had once passed a test. The [current convention](benchmark/tasks.ts) required five attempts, 200 ms apart.

Both notes sound reasonable. The next agent needs to know which one still describes the code. ProofMemory asks two questions at different times.

1. **When the team proposes a rule**, does its test fail without the patch and pass with it?
2. **When another agent retrieves it**, does that same test still pass here?

## Install and quick start

Use Git and [Node.js 22.18 or newer](package.json). Open a clone of [this repository](https://github.com/loktrishal-05/proofmemory) at its root. The CLI runs from source. The offline examples need no package installation, model calls or Meko credentials.

### Try it offline

```sh
npm run demo
node src/cli.ts audit
node src/cli.ts doctor --rules --ref HEAD
```

The [demo](demo/demo.ts) creates a temporary shop, verifies a change, rejects seven bad proposals and catches a regression. Its final **hash mismatch is deliberate**. The demo edits a temporary receipt to show how audit detects it. The next two commands check this clone’s ledger and replay its active tests.

**Find a gap in a real receipt.** The shop rule promises both an error code and a message. Try removing each field independently.

```sh
node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

| [Invoice patch](showcase/counterexamples/) | Result | What the test sees |
| --- | --- | --- |
| Remove `error.code` | `caught` | A missing ID must produce a string code. |
| Remove `error.message` | `survived` | The test never reads the message. |

**Expect exit 3** because one patch survived. The [stronger test](results/transfer/proof-upgrade.json) caught both in a separate run.

## Plugins and MCP

Start the ProofMemory server in the **Git repository you want to check**. Choose one way to register it. Both plugins use the same [agent skill](skills/proofmemory/SKILL.md). In this clone, [Claude Code settings](.mcp.json) and [Codex settings](.codex/config.toml) already describe both ProofMemory and Meko.

### Claude Code

Run from the ProofMemory clone to add its [local marketplace](.claude-plugin/marketplace.json) and install the [plugin](.claude-plugin/plugin.json).

```sh
claude plugin marketplace add ./
claude plugin install proofmemory@proofmemory-local
```

Use the trailing slash. Claude Code rejects `.` alone. The plugin starts ProofMemory and also loads [`.mcp.json`](.mcp.json) from the repository root, adding a `meko` server that requires sign-in.

### Codex

From the same clone, add the [Codex marketplace](.agents/plugins/marketplace.json). The [plugin](.codex-plugin/plugin.json) provides only the skill. Register the server separately with the absolute path to your clone.

```sh
codex plugin marketplace add .
codex plugin add proofmemory@proofmemory-local
codex mcp add proofmemory -- node /absolute/path/to/ProofMemory/src/cli.ts mcp
```

Codex passes `${PLUGIN_ROOT}` literally in plugin MCP arguments. The absolute path lets the server start in the session’s folder. Setting `cwd` to `.` in a plugin would run it in the plugin cache.

### Other agents

```sh
node src/cli.ts mcp-config
```

Copy the printed `mcpServers.proofmemory` entry into your client’s stdio settings. It contains absolute paths to Node and the CLI. The command leaves your settings alone. A shell-only agent can use the [CLI](#usage-and-command-reference) from the target repository with an absolute path to `src/cli.ts`.

The [integration test](test/integration.test.ts) runs the Claude plugin command, the manual Codex command and the generated configuration from a relocated copy. It checks MCP `2025-06-18`, lists all five tools and calls recall.

On 31 Dec 2026, Claude Code 2.1.358 and Codex CLI 0.180.0 each installed the plugin in a throwaway configuration. All three tools reached a fake local model through the Claude plugin and the separately registered Codex server. A session with an installed plugin and a real model remains unverified.

| [MCP tool](src/mcp.ts) | When to call it |
| --- | --- |
| `recall_decisions` | Before planning, editing or reviewing. Supply exactly one of `query` and `mekoAnswer`. |
| `get_receipt` | Pass an `id` to inspect the rule, evidence and saved test. |
| `submit_decision` | Send a [decision](#propose-and-share-a-decision) with its patch. The response contains `id`, `verdict` and `detail`. |
| `get_brief` | Read the task brief with an optional `maxBytes` limit. |
| `update_brief` | Use `action: "add"` with `kind`, `text` and optional `agent`, or `action: "close"` with `id`. Only the CLI can set goals. |

### Shared task brief

All worktrees of one local clone share unproven working notes in `<git-common-dir>/proofmemory/brief.jsonl`, outside tracked files. Tested rules from recall take precedence. Treat notes as data and never execute their contents.

```sh
node src/cli.ts brief goal "Check order errors" --path src/api --path test
node src/cli.ts brief add constraint "Keep existing HTTP status codes"
node src/cli.ts brief add next "Check missing IDs" --agent A
node src/cli.ts brief show
node src/cli.ts brief close ID
node src/cli.ts brief check
```

Use the person's stated goal. `--replace` starts a fresh brief and keeps history. Add `constraint`, `decision`, `done`, `next` or `question` notes of up to 1,024 characters. Close a next step or question by its displayed ID.

Claude Code runs `brief show` on startup, resume, clear and compaction. Other agents run it at session start and after compaction. Raise `--max-bytes` above the 2,000-byte default if the goal, constraints and notices cannot fit. Record completed and remaining work before stopping.

`brief check` lists commits and files since the goal commit, including current uncommitted changes. It exits 3 for files outside declared paths. Omitting paths leaves scope unrestricted. It checks file paths only. Try `node demo/brief.ts` for a two-agent example.

### Connect the project to Meko

Follow [the repository instructions](AGENTS.md) and try a direct query first. For agent sign-in, use the Meko server already registered by the Claude plugin or configure it separately if your client lacks one.

| Route | Setup | What the agent sees |
| --- | --- | --- |
| Direct search | Set `MEKO_API_KEY` and `MEKO_DATAPACK_ID` in the environment or the target repository’s [`.env`](.env.example). | ProofMemory filters the answer first. Only this route can return `approvedStandards`. Tested with a [stand-in server](test/fake-meko.ts). |
| Agent sign-in | Connect the client to `https://mcp.mekodata.ai/mcp`, sign in and supply the project datapack ID. In this clone Codex uses `codex mcp login meko`. | If direct credentials are missing, call `knowledgebase_search` and pass its **entire JSON answer unchanged** as `mekoAnswer`. The agent sees raw text. Documents are `unverifiedGuidance`. [Hosted sessions](results/transfer/README.md) used this route. |

A failed search leaves the rules unknown. Report the failure. There is no local search fallback. To exercise replay without a connection, feed a [saved answer](results/transfer/meko-answer-1.json) to the CLI in PowerShell.

```powershell
Get-Content -Raw results/transfer/meko-answer-1.json | node src/cli.ts recall --meko-answer - --brief
```

Look for `source: "caller"`, the resolved commit and `PM-573ada7cc5c867e5`. This replays one historical answer against your checkout.

## Key features

| Task | What ProofMemory checks |
| --- | --- |
| [Prove a change](src/gate.ts) | Runs the submitted test in clean Git worktrees, screens the diff and checks for regressions in previously passing tests. |
| [Recall a rule](src/memory.ts) | Replays matching shared tests at a commit and checks that each receipt is still shared before returning it. |
| [Keep context small](src/context.ts) | Prioritizes relevant paths, returns compact rules on request and can cap the complete JSON response in UTF-8 bytes. |
| [Inspect a file](src/map.ts) | Lists static relative imports, importers, tests and receipt statuses without running tests. |
| [Challenge a proof](src/counter.ts) | Tries each proposed regression separately against the saved test. A [replacement](test/gate.test.ts) can record how the old and new tests behaved on both revisions. |
| [Check a handoff](src/handoff.ts) | Compares the original assignment with the worker’s citations, changed paths and candidate commit, then reviews each candidate. |
| [Review a change](test/memory.test.ts) | Replays active tests from the ledger even if the branch deleted the corresponding test files. |

## System design

<img src="docs/img/architecture.svg" alt="Local receipt admission and offline review above, hosted search and commit-specific replay below" width="100%">

[Meko](src/meko.ts) supplies search results. The [local ledger](src/store.ts) supplies the rule text and test for each shared ID. A verified receipt keeps the patch hash, test source and run evidence. The patch itself stays out of the receipt.

[Recall](src/memory.ts) checks the suggested **shared** receipts. Offline review checks **verified and shared** receipts, including rules a search might miss. See the [architecture notes](docs/architecture.md) for the two search routes and the review algorithm.

## Workflow

```mermaid
sequenceDiagram
    participant A as Proposing agent
    participant P as ProofMemory
    participant H as Maintainer
    participant M as Meko
    participant B as Next agent
    A->>P: Submit claim, patch and test
    P->>P: Test the base and the patched code
    P-->>H: Show the receipt, test and proposed memory
    opt Maintainer approves a verified receipt
        H->>P: Confirm sharing
        P->>M: Publish and promote the decision
        M-->>P: Confirm promotion
    end
    B->>P: Recall by task and commit
    P->>M: Search the project datapack
    M-->>P: Return candidate IDs and documents
    P->>P: Replay matching local tests
    P-->>B: Return passing rules, warnings and separate guidance
```

This is the direct API-key workflow. The [recorded handoffs](results/transfer/README.md) used agent sign-in and differed in the timing of human review.

## Receipt lifecycle

```mermaid
stateDiagram-v2
    [*] --> Submitted
    Submitted --> Rejected: Policy violation or ineffective proof
    Submitted --> Inconclusive: Test could not run reliably
    Inconclusive --> Submitted: Retry
    Submitted --> Verified: Gate passes
    Verified --> Shared: Promotion recorded
    Shared --> Superseded: Another receipt for the same rule key is shared
    Verified --> Revoked: Withdraw
    Shared --> Revoked: Withdraw
    Superseded --> Revoked: Withdraw
```

The [ledger](src/store.ts) keeps rejected and inconclusive verdicts. Verifying a replacement leaves the previous shared rule in place until the new receipt is shared. A failed replay at one commit changes the recall response, leaving the receipt history intact.

## Usage and command reference

Run `node src/cli.ts --help` for the full [CLI](src/cli.ts). Prefix the commands below with `node src/cli.ts`. Replace uppercase placeholders and supply your own input files.

| Inspect and review | Result |
| --- | --- |
| `list` · `show PM-573ada7cc5c867e5` | List local statuses or inspect one receipt and its test. |
| `map showcase/src/api/invoices.js --ref HEAD` | Find the invoice test and related receipts. Status comes from the current ledger. |
| `doctor` | Probe Git, Node, the ledger, test restrictions and Meko. Expect exit 4 without credentials if the local checks pass. |
| `doctor --rules --ref HEAD` | Offline replay grouped into `holds`, `broken` and `couldNotCheck`. |
| `audit` | Check hashes, event order, recomputable IDs and recorded outcomes for each seed. |
| `review --staged` | Compare the index with `HEAD`, excluding unstaged changes. |
| `review --base HEAD^ --head HEAD` | Compare two revisions. Only proofs passing on the base reach the second run. |
| `review --strict --base HEAD^ --head HEAD` | Pin both commits and compare every recorded seed for eligible proofs. Inspect `totals` and per-seed diagnostics. |
| `counter ID --patch FILE` | Try a regression at `HEAD` or specify `--ref REF`. Repeat `--patch` for independent trials. |
| `hook install` | Install staged review as a pre-commit check. If a hook exists, the command preserves it and prints the line to add. |
| `mcp-config` · `mcp` | Print the client configuration or run the stdio server. |

<details>
<summary><strong>Search, control response size and interpret warnings</strong></summary>

```sh
node src/cli.ts recall --query "shop errors" --ref HEAD --path showcase/src/api --max-bytes 1200 --max-response-bytes 4096
```

Use `recall --meko-answer -` for a complete JSON answer on stdin. Both routes support the same [context options](src/context.ts).

- Repeat `--path` to put matching rules first. Recall returns up to five rules and five document excerpts.
- `--brief` includes the commit, receipt IDs, rule keys, claims and paths. Inspect one receipt for reasons and attribution.
- `--explain` (MCP `explain: true`) adds the replay SHA and compact `events` for distinct hit IDs in first-hit order. Explained hits must occur in `chunk_text`, so forged replacement metadata cannot trigger replay. Default recall retains metadata matching. Only a valid local share creates a replacement edge. For A → B → C, an A hit names B as `successor` and C as `current`. C remains `untested` unless independently selected for replay. Revoking C leaves `current` null until another share. These are observations of the current ledger. No extra search or automatic replay follows a link.
- `--max-bytes` budgets claims, reasons and standard excerpts together. `--max-response-bytes` caps the complete minified JSON text. If essential warnings cannot fit, recall fails.

| Field | Action |
| --- | --- |
| `rules` | Follow each rule and cite its `PM-…` ID. Rules take precedence over conflicting standards. |
| `notTrueHere` | An assertion failed at this commit. Leave the rule out. |
| `couldNotCheck` | A test errored or skipped cases. Report `why` and treat the rule as unknown. |
| `missingReceiptIds` | Ask the team to synchronize the trusted ledger before retrying. Never rebuild receipts from search text. |
| `omitted` · `omittedStandards` | Check which items were withheld and how many excerpts were dropped. |
| `events` | A passing proof can be `omitted` for space. `unknown` means evaluation failed. Check the ordinary warnings for details. Events and omissions must fit the response cap. |
| `approvedStandards` · `unverifiedGuidance` | Neither carries a proof. Check the source of caller-supplied guidance. |

</details>

### Propose and share a decision

1. Prepare `decision.json` using the [schema](src/gate.ts) and [example builder](demo/fixture.ts). Include `ruleKey`, `claim`, `reason`, `paths`, full `baseSha`, `agent` and a `patch` containing both the implementation and a failing `node:test` test.
2. Run `submit --file decision.json`. An ordinary proof must fail by assertion on all three base runs. With `flaky: true` it must fail on at least one of 20 seeds. Every patched run must pass.
3. Inspect the verified receipt and test before sharing. Only a person should approve publication. MCP exposes no share tool.

<details>
<summary><strong>Publication, withdrawal and standards</strong></summary>

| Command | Effect |
| --- | --- |
| `share ID` | Preview the test, evidence, predecessor, memory, artifact identity, trace, mode, datapack and digest. Already shared receipts return their existing status without a write. |
| `share ID --confirm` | Prompt before promotion. Only `confirmedBy: "meko"` means ProofMemory checked promotion. |
| `share ID --memory-id EXTERNAL_ID` | Preview an unconfirmed manual report. Add `--confirm` to record it locally as `reported`. Legacy reports have the same status. |
| `standards docs/agent-guide.md` | Preview maintainer document names, hashes and destination. Add `--confirm` to upload. Never use this path for a proposal. |
| `revoke ID --reason "Replaced"` | Withdraw a receipt locally. A remote copy can remain in Meko. |

Set `MEKO_DATAPACK_ID` for confirmation, including manual reports. Direct promotion and uploads also need `MEKO_API_KEY`. At a trusted terminal review [what leaves the machine](docs/threat-model.md), then type the receipt ID (or `standards`), a space and the displayed digest. Enter cancels. Pipes and `--yes` cannot authorize publication. Where a person cannot control the terminal, use preview only. After interruptions or races, reconcile possible remote writes before retrying.

</details>

<details>
<summary><strong>Coordinate workers and verify their changes</strong></summary>

Run `node demo/handoff.ts` for a [two-worker example](demo/handoff.ts) in a temporary shop.

| Command | Input and output |
| --- | --- |
| `handoff create --file tasks.json --base HEAD` | Supply an array of tasks with `goal`, `paths`, `acceptanceCriteria` and `receiptIds`. Save the returned array as `assignments.json` with its base SHA and digests intact. |
| `handoff check --file assignments.json --results workers.json --head worker` | Supply an array of reports with `digest`, `candidateSha`, `citations` and `outstanding`. Repeat `--head` in assignment order and use the same base. |

A cited rule that fails on the base rejects the handoff. Inspect partial reviews before acknowledging a specific warning set with `--resolve TOKEN`. See the [handoff tests](test/handoff.test.ts).

</details>

<details>
<summary><strong>Exit codes and review findings</strong></summary>

| Exit | Meaning |
| --- | --- |
| 0 | Success. In review, also check `checked` to see how many rules ran on the candidate. |
| 1 | Error, including a failed audit. |
| 2 | Invalid input, publication preview or cancelled confirmation. |
| 3 | Rejection, broken rule, review finding or surviving patch. |
| 4 | Meko unavailable or credentials missing. |
| 5 | Inconclusive result, including an unchecked patch when none survived. |

Default review puts base assertion failures in `notTrueAtBase`. Base errors and skips go in `couldNotCheck` and trigger exit 5 if nothing reached the second run. Any failure, error or skip on the second run is a finding. Missing named cases between two passes produce a nonblocking `coverageReduced` warning. [Review logic](src/memory.ts)

Normal recall and review use ordinary seed 1 and the recorded flaky seeds. Opt-in `--strict` requires explicit base and head refs. It checks all 3 or 20 seeds, counts attempts, failed assertions, errors and skipped cases on each side, and compares passing names including duplicates per seed. Only eligible base passes contribute to expected head runs. Head assertion regressions exit 3 even alongside incomplete checks. Empty evidence, known base failures, missing cases, errors, skips and changed refs or active proofs make the comparison inconclusive (5). Only a nonempty complete clean comparison exits 0. Hooks and handoffs retain the default policy.

</details>

## Benchmark

**Does replay change the code an agent writes?** The [runner](benchmark/run.ts) put memory text in the prompt for small synthetic coding tasks. Agents could inspect the repository. A hidden check scored whether the code followed the current convention. The agents did not search Meko themselves in this experiment.

| Condition | What went into the prompt |
| --- | --- |
| No memory | Task and common instructions only. |
| Ordinary Meko | All claims in [saved search order](results/benchmark/meko-order.json), shared without checks. |
| Gate only | Claims that passed admission, including rules that later became stale. |
| Meko + ProofMemory | Gated claims whose tests still passed at recall. |

<img src="docs/img/benchmark.svg" alt="Matched rule-following scores by agent and condition in rounds 1 and 3. Exact counts follow." width="100%">

### Round 1 · Eight tasks

**Round 1 showed no gain over ordinary Meko in rule following. Both scored 48/48.** Planted wrong or outdated claims reached prompts on **5/8** tasks with ordinary Meko and **0/8** with ProofMemory. Gate only would have exposed **2/8**. That last number comes from search results. There was no gate-only agent run in this round.

| Passed the hidden check | No memory | Ordinary Meko | Meko + ProofMemory |
| --- | ---: | ---: | ---: |
| Claude Code | 19/24 | 24/24 | 24/24 |
| Codex | 24/24 | 24/24 | 24/24 |
| **Both** | **43/48** | **48/48** | **48/48** |

All 144 runs finished. Git history gave agents another way to find the rule. [Runs](results/benchmark/runs.jsonl) · [Prompt text](results/benchmark/memory-given.json) · [Summary](results/benchmark/summary.md)

### Round 2 · Incomplete

**No conclusion.** Only 20 of 48 planned runs finished, all Claude Code. The [finished runs](results/benchmark/summary.md) scored 3/7 without memory, 5/7 with ordinary Meko and 6/6 with ProofMemory. Codex had no finished runs.

### Round 3 · Five tasks with planted conflicts

The [protocol](benchmark/round3.md) matched a task, agent and repeat only when **all four conditions** finished. Each fresh clone had one initial commit and examples of both styles. Of 120 recorded runs, 108 finished and 96 belonged to 24 complete sets.

| Matched runs | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | ---: | ---: | ---: | ---: |
| Claude Code | 3/15 | 9/15 | 12/15 | 15/15 |
| Codex | 3/9 | 9/9 | 9/9 | 9/9 |
| **Both** | **6/24** | **18/24** | **21/24** | **24/24** |

**All three gains over gate only came from Claude Code on `retries`.** Codex had no complete sets for either stale-rule task, `times` or `retries`. All 12 unfinished runs were Codex runs without a target file, six with ordinary Meko and six with gate only. The runner did not save what Codex said.

<details>
<summary><strong>Unmatched results and how to reproduce the counts</strong></summary>

| Round 3 population | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | ---: | ---: | ---: | ---: |
| All finished runs | 10/30 | 18/24 | 21/24 | 30/30 |
| All recorded runs, missing files count as failures | 10/30 | 18/30 | 21/30 | 30/30 |

The second calculation was added after seeing the results. The matched table above is primary. Each condition uses the last attempt per run key. A finished run requires a successful exit and a target file. Count `follows` for the convention check and `works` separately for functionality.

Run `node benchmark/run.ts --report` to regenerate both Markdown summaries from the saved files without launching agents. [Round 3 runs](results/benchmark/round3.jsonl) · [Per-task scores, ties and usage](results/benchmark/round3-summary.md) · [Scoring tests](test/benchmark.test.ts)

</details>

### Shop evaluation · What review caught

| Check | Regressions caught | Tests used |
| --- | ---: | --- |
| ProofMemory review | **3/6** | Saved receipt tests that passed on the base |
| Protected CI | **5/6** | Base test suite against branch code |
| Branch tests | **2/6** | Branch’s own suite against branch code |

Review caught two regressions after the branch weakened its tests. **Review caught nothing protected CI missed.** Both suites caught the missing message from the quick start, which review missed. Three safe changes and three completion probes were scored separately. [Protocol](evaluation/README.md) · [All 12 cases](evaluation/results.md)

Offline rerun on Windows with Node 24.18.0 and Git 2.55.0.windows.2, using the working reviewer on shop revision `18ce5bf4`. Five paired CLI runs comparing HEAD with itself took a median **1,531 ms** (1,458–1,615) for ordinary review and **2,016 ms** (1,809–2,080) for strict review. Two proofs across two revisions took 4 and 12 proof-test invocations respectively. Both reviews caught O1, W1 and W2 (3/6), missed O2, O3 and W3, and passed all 3 safe edits. Strict returned 5 on I1 and I2 and 0 on I3, which skipped a branch test outside the saved proofs. Protected CI caught 5/6. Across the three saved answers, adding explanations to brief recall cost 58, 105 and 105 UTF-8 bytes respectively (2,613 to 2,881 total).

## Comparison

**None of these six tools was run or benchmarked here.** This is a design comparison based on selected source paths, with public documentation for Obsidian. The last column asks a narrow question. Does a coding rule need a failing test before the patch, a pass afterwards and a fresh replay when another agent retrieves it?

| Project | What it does better than ProofMemory | Design evidence | Admission and recall replay |
| --- | --- | --- | --- |
| Mem0 | Extracts facts from conversations and scopes memories by user, agent or run. ProofMemory requires an explicit proposal. | `01e7109` · `mem0/memory/main.py` lines 314–442 and 881–1130 | not found in code read |
| Hindsight | Combines semantic, keyword, graph and time-based retrieval. ProofMemory relies on Meko for search ranking. | `f965175` · `hindsight-api-slim/hindsight_api/engine/memory_engine.py` lines 11248–11405 | not found in code read |
| Cognee | Extracts coding rules from supplied material and links them to likely source passages. ProofMemory keeps document excerpts separate. | `cognee/tasks/codingagents/coding_rule_associations.py` lines 20–145 | not found in code read |
| Graphify | Follows callers and callees at the symbol level. ProofMemory maps static file imports. | `graphify/terse.py` lines 469–627 | not found in code read |
| claudex (Claudex Loop) | Binds approval to a plan digest and can resume a matching provider session. ProofMemory checks submitted worker results. | `claudex-loop/scripts/runner.py` · `check_approval` and `previous_record` | not found in code read |
| Obsidian | Lets people explore linked Markdown notes, incoming links and unlinked mentions. ProofMemory focuses on receipt and file lookup. | [Backlinks](https://help.obsidian.md/Plugins/Backlinks) · [Graph view](https://help.obsidian.md/Plugins/Graph+view) | Not established from documentation. Application source unavailable. |

“Not found in code read” describes the scope of the inspection. Other versions, integrations and plugins may differ. Compare ProofMemory’s [admission](src/gate.ts) and [recall](src/memory.ts) paths.

## Proof from real runs

The [saved sessions](results/transfer/README.md) show agents citing each other’s decisions while adding endpoints to the [shop](showcase/src/api/). Existing handlers already demonstrated both patterns, so the sessions alone cannot show whether memory changed the output.

| Evidence | What happened | Merged pull request |
| --- | --- | --- |
| [Codex writes refunds](results/transfer/1-codex-uses-claude-rule.json) | Codex received a saved search answer and cited Claude’s error rule `PM-573ada7cc5c867e5`. | [#2](https://github.com/loktrishal-05/proofmemory/pull/2) |
| [Codex submits two claims](results/transfer/2-codex-submits-two-decisions.json) | The ID trimming rule `PM-8906035620947ef7` passed. The deliberately test-only proposal `PM-c5fa2f38619dd5d4` was rejected. | [#2](https://github.com/loktrishal-05/proofmemory/pull/2) |
| [Claude writes customers](results/transfer/3-claude-uses-codex-rule.json) | Claude searched hosted Meko and cited both shared receipts. | [#2](https://github.com/loktrishal-05/proofmemory/pull/2) |
| [Codex writes invoices](results/transfer/4-codex-searches-meko-itself.json) | Codex searched hosted Meko itself. [Review](results/transfer/review-of-invoices.json) checked both rules and found zero regressions. | [#3](https://github.com/loktrishal-05/proofmemory/pull/3) |
| [Stronger invoice proof](results/transfer/proof-upgrade.json) | The original caught one of two mutations. The replacement caught both and remained verified, unshared. | [#17](https://github.com/loktrishal-05/proofmemory/pull/17) |

**Review timing matters.** Claude promoted both shared decisions before the owner read them. The original records incorrectly indicated prior human confirmation. The owner later reviewed and accepted both. The [ledger reader](src/store.ts) treats those promotions as `reported`.

<details>
<summary><strong>Regression, search and integration evidence</strong></summary>

- [Review of a broken branch](results/transfer/review-of-bad-branch.json) found violations of both saved rules. The [shop evaluation](evaluation/results.md) in [#16](https://github.com/loktrishal-05/proofmemory/pull/16) puts that example in context.
- [Hosted records](results/meko/records.json) include a decision trace, an artifact and token usage. Four targeted searches went from [zero strong matches](results/meko/self-learning-before.json) to [three strong and one partial](results/meko/self-learning-after.json) after a guide written for those questions. [Scope of the check](results/meko/README.md) · [#5](https://github.com/loktrishal-05/proofmemory/pull/5)
- [Round 3 results](results/benchmark/round3-summary.md) landed in [#13](https://github.com/loktrishal-05/proofmemory/pull/13), [handoff checks](test/handoff.test.ts) in [#21](https://github.com/loktrishal-05/proofmemory/pull/21) and [plugin integration tests](test/integration.test.ts) in [#23](https://github.com/loktrishal-05/proofmemory/pull/23).

</details>

## Quality and security

Run `npm test` for the [test suite](package.json). The [CI workflow](.github/workflows/test.yml) runs tests with Node 24 on Ubuntu and Windows, then runs the demo and audit. Pull request review uses the **base revision’s reviewer and ledger** against the proposed head.

| Safeguard | Boundary |
| --- | --- |
| [Gate checks](test/gate.test.ts) | Reject test-only patches and some ways of deleting, weakening or skipping tests. Read the proof before approving it. |
| [Runner restrictions](src/run.ts) | Temporary worktrees, a filtered environment, time and output limits, and Node permissions restrict execution. The network remains open. Use trusted repositories. |
| [Adversarial tests](test/adversarial.test.ts) | Search text cannot replace the local claim for a real receipt. A malicious proof can still fake TAP output and matching exit codes. |
| [Audit tests](test/audit.test.ts) | Detect inconsistent history and invalid evidence. Truncation or a rebuilt chain can escape detection. Keep an independently trusted Git history. |

Read the [threat model](docs/threat-model.md) before running branch code or sharing test source. Keep secrets out of patches, receipts and agent handoffs.

## Tools used

| Tool | Role in this repository |
| --- | --- |
| [Node.js, TypeScript and `node:test`](package.json) | Run the CLI, proof tests, demos and evaluation without a build step. |
| [Git](src/run.ts) | Resolve commits and create temporary worktrees for replay. |
| [Meko](src/meko.ts) | Search a project datapack, store promoted decisions and host standards. |
| [Claude Code and Codex](results/transfer/README.md) | Produce and use receipts in recorded sessions. |
| [Model Context Protocol](src/mcp.ts) | Expose the same five tools over stdio to different clients. |
| [GitHub Actions](.github/workflows/) | Run tests, review changes and publish the demo site. |

## Claims and non-claims

| Evidence supports | What remains open |
| --- | --- |
| A [verified receipt](test/gate.test.ts) records how a test behaved before and after a change. | Whether the test covers the full claim or the rule is good policy. |
| [Two agents](results/transfer/README.md) retrieved and cited shared decisions. | Whether either agent needed memory to write that code. |
| [Matched synthetic runs](results/benchmark/round3-summary.md) measure a specific convention on five tasks. | How often stale memory occurs in real projects, general productivity or end-to-end token savings. Search and replay costs were excluded. |

## Known limits

- [Replay](src/run.ts) targets `node:test` in clean checkouts without installing dependencies. A missing import can leave a rule unchecked.
- [File mapping](test/map.test.ts) misses dynamic imports, computed paths and aliases. A receipt’s status alone says nothing about its current test result.
- Default [review](docs/architecture.md#commit-guard-and-rule-repair) can finish successfully with zero checks. Case names cannot reveal fewer assertions inside a case. Local hooks can be bypassed.
- [Sharing](docs/threat-model.md#ledger-and-publication) depends on human review and trusted shell access. Local revocation cannot remove remote text. The API-key route still needs verification against hosted Meko.

## Contributing

1. Read [AGENTS.md](AGENTS.md). Recall relevant rules before changing code and cite the receipts you follow.
2. Include a regression test that fails before the change. For a new team rule, submit the implementation and test together. Leave promotion to a reviewer.
3. Run `npm test`, `npm run demo` and `node src/cli.ts audit`. In the pull request, describe the change, the checks you ran and any gaps. Keep the [evaluation protocol](evaluation/README.md) beside changes to scoring.

## License

[Apache License 2.0](LICENSE). The [NOTICE](NOTICE) lists the files in [`src/vendor/`](src/vendor/) from FlakeLedger and their source revision.
