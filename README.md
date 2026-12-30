# ProofMemory

**ProofMemory lets one coding agent check another agent’s decision before writing code.** Claude Code and Codex search the same [Meko](https://mekodata.ai) datapack. At recall, ProofMemory reruns the matching shared tests from the local ledger at the requested commit. The next agent gets the passing rules and can cite their receipts.

Entry for ContextCon (HackerEarth x YugabyteDB), Challenge 1: "One Memory, Every Coding Agent".

**[Live demo page](https://loktrishal-05.github.io/proofmemory/)** · [HTML slides](docs/site/slides.html) · [Submission](docs/submission.md)

## Evidence

In the [saved sessions](results/transfer/README.md), Claude applied Codex’s ID trimming rule to customers and Codex applied Claude’s error rule to invoices. Both searched hosted Meko themselves. Existing handlers already showed both patterns. Claude promoted both receipts before the owner read them. The owner reviewed and accepted them later.

### Shop evaluation

On this small shop, **branch tests caught 2 of 6 regressions, protected CI caught 5 and ProofMemory review caught 3**. Review caught nothing protected CI missed. Protected CI ran the base test suite on branch code. ProofMemory adds a way to carry a decision and its test to another agent at recall. [Protocol](evaluation/README.md) · [Results by case](evaluation/results.md)

### Benchmark

The runner put memory text in prompts for small synthetic tasks. Ordinary Meko shared every claim unchecked.

**[Round 1](results/benchmark/summary.md) showed no gain in rule-following over ordinary Meko.** Agents followed the rule in 43/48 runs without memory and 48/48 with each memory system. They could read Git history. Planted bad claims reached prompts on 5/8 tasks with ordinary Meko and 0/8 with ProofMemory. The gate alone would have let them through on 2/8.

**[Round 3](results/benchmark/round3-summary.md)** tested all four conditions on five small synthetic tasks with planted conflicts.
Recall excluded two outdated rules that passed the gate. All three matched gains over the gate alone came from Claude on `retries`.
Of 120 recorded runs, 108 finished. The [protocol](benchmark/round3.md) matched each task, agent and repeat only when all four conditions finished.

| Followed the rule | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | --- | --- | --- | --- |
| Matched runs (primary) | 6/24 | 18/24 | 21/24 | 24/24 |
| All recorded runs (added after seeing the results) | 10/30 | 18/30 | 21/30 | 30/30 |

The second row counts a missing target file as a failure to follow the rule. All 12 unfinished runs were Codex runs without a target file, six with ordinary Meko and six with gate only. The runner did not save what Codex said.

**[Round 2](results/benchmark/summary.md) is incomplete.** Only 20 of 48 planned runs finished, all Claude. We draw no conclusion.

## How it works

1. **Admission.** The gate runs the same test in clean checkouts. Verification requires an assertion failure without the change and a pass with it.
2. **Recall.** Meko suggests receipts. The ledger supplies the claim, reason and test. Only shared receipts that pass replay can enter `rules`.
3. **Review.** The optional hook and branch review replay verified and shared tests offline, even if the branch deletes its own copies.

```mermaid
flowchart LR
  A[Claude Code / Codex] -->|submit_decision| G[Proof gate]
  G -->|every verdict| L[(Receipt ledger)]
  L -->|a person reads the receipt and test before sharing| M[(Meko datapack)]
  A -->|recall_decisions| R[Recall]
  M -->|which receipts match| R
  L -->|rule text and test| R
  R -->|re-tested at this commit| A
  L --> V[Commit guard and branch review]
```

## Try it offline

From a fresh clone with Git and Node.js 22.18 or newer, run these commands without installing packages.

```sh
npm test
npm run demo
```

The demo uses a temporary repository. To see a gap in a real receipt, try both [invoice patches](showcase/counterexamples/) against its saved test.

```sh
node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

**Expect exit 3.** Receipt `PM-573ada7cc5c867e5` checks that a missing ID produces a string `error.code`. The code patch is marked `caught` and the message patch `survived`. The receipt never checks `error.message`.

## Connect Meko

[AGENTS.md](AGENTS.md) asks agents to call `recall_decisions` with `query` first.

- **Agent sign-in** worked against [hosted Meko](results/meko/README.md). Sign in to the project’s Meko MCP server and give the agent the datapack ID. Without a key, the agent reads the raw `knowledgebase_search` answer and passes it whole as `mekoAnswer`.
- **API key** access was tested only against a stand-in server. Set `MEKO_API_KEY` and `MEKO_DATAPACK_ID` as in [.env.example](.env.example). With `query` alone ProofMemory searches and filters results before the agent sees them.

A person should read the receipt and test before sharing. See [architecture](docs/architecture.md#two-ways-to-reach-meko) for both paths. Meko failures have no local search fallback.

## Coding agents

Install in Claude Code (2.1.275 or later):

```text
/plugin install proofmemory --marketplace loktrishal-05/proofmemory
```

Claude Code and Codex use the local `proofmemory@proofmemory-local` plugin and [one shared skill](skills/proofmemory/SKILL.md), including handoffs for restricted agents. For other clients, `node src/cli.ts mcp-config` prints stdio JSON with absolute paths and changes no settings. Start the server in the target Git repository. The fixtures test MCP `2025-06-18`.

## Commands

Run them as `node src/cli.ts <command>` inside a Git repository.

| Command | What it does |
| --- | --- |
| `submit --file decision.json` | Tests a decision and writes a receipt |
| `list`, `show ID` | Lists receipts, or prints one with its evidence and test |
| `map FILE [--ref REF]` | Maps static relative imports, importers and tests at a commit (default `HEAD`) plus current ledger statuses without replay. Misses dynamic imports, computed paths and aliases. |
| `share ID --yes` | Publishes a verified decision to Meko. Without `--yes` it previews the receipt, test and memory text |
| `share ID --yes --memory-id ID` | Records a manual promotion as `reported`. Only `confirmedBy: "meko"` indicates a checked promotion. |
| `standards FILE...` | Uploads style guides, decision records or API rules to Meko. Requires an API key. |
| `recall --query TEXT [--ref REF] [--path FILE]... [--max-bytes N]` | Replays suggested shared tests at `HEAD` or `REF`. Repeat `--path` to rank matches first. Only direct searches return `approvedStandards`. |
| `recall --meko-answer -` | Reads the whole `knowledgebase_search` JSON answer from stdin. The same replay options apply. Documents appear in `unverifiedGuidance`. |
| `counter ID --patch FILE [--patch FILE...] [--ref REF]` | Tries patches independently at `HEAD` or `REF`. Exits 3 for any survivor, otherwise 5 for any unchecked patch, otherwise 0. |
| `handoff create --file tasks.json [--base REF] [--query TEXT]` | Give each task a `goal` and lists of `paths`, `acceptanceCriteria` and `receiptIds`. Save the returned array with its base SHA and digests. An optional query searches once for the batch. |
| `handoff check --file assignments.json --results workers.json --head REF [--head REF...] [--base REF]` | Keep the original assignments. Supply current heads in assignment order and an array of worker reports with `digest`, `candidateSha`, `citations` and `outstanding`. Both commands default to base `HEAD`. Inspect partial reviews before acknowledging a specific warning set with `--resolve TOKEN`. Try `node demo/handoff.ts`. |
| `review --base HEAD^ --head HEAD` | Compares two commits using tests that passed on the base |
| `review --staged` | Compares the staged snapshot with `HEAD`, ignoring unstaged edits |
| `hook install` | Installs a pre-commit hook in Git's configured hooks directory. If a hook already exists, prints the line to add by hand and leaves the file alone. |
| `revoke ID --reason TEXT` | Stops using a decision |
| `audit` | Checks hashes, event order, recomputable IDs and verified receipts’ per-seed evidence offline |
| `doctor` | Checks Node, Git, the test limits and Meko |
| `doctor --rules [--ref REF]` | Replays verified and shared rules offline at `HEAD` or `REF` without changing the ledger. Exits 0 if all hold, 3 if any break, or 5 if checks are inconclusive and none break. |
| `mcp` | Serves `submit_decision`, `recall_decisions`, `get_receipt` |

A decision file has `ruleKey`, `claim`, `reason`, `paths`, `baseSha` (full commit), `patch` (from `git diff --binary`), `agent` and optionally `flaky`.

Exit codes are 0 for success, 1 for an error, 2 for bad input or a share preview, 3 for rejection, a finding or a surviving patch, 4 for Meko unavailable and 5 for an inconclusive result.

### Reading the output

- **Brief recall** (`--brief` or MCP `brief: true`) includes the resolved commit and exact rules. Use `show ID` or `get_receipt` for reasons, attribution and evidence. `--max-response-bytes N` (MCP `maxResponseBytes`) caps the entire minified UTF-8 JSON text and fails if warnings cannot fit. MCP submissions return only `id`, `verdict` and `detail`.
- **Recall** returns up to five rules then five document excerpts. For `missingReceiptIds`, synchronise the trusted project ledger and retry. The UTF-8 budget covers claims, reasons and standard excerpts together. Whole items that do not fit are skipped. See `omitted` and `omittedStandards`. Failed assertions (`notTrueHere`) and unknowns (`couldNotCheck`, including errors and skips) expose only `id`, `ruleKey` and `why`.
- **Review** reports `elapsedMs`. Base assertion failures go in `notTrueAtBase`. Base errors and skips go in `couldNotCheck` and trigger exit 5 only if `checked` is zero. Any second-run failure, error or skip is a finding (exit 3). Otherwise review exits 0. Missing case names between passing runs produce nonblocking `coverageReduced` warnings.
- **Replacement** with the same `ruleKey` records how the old and new tests ran on base and patched code in `evidence.replacement` when a prior shared or verified receipt exists. The comparison informs the share preview without changing the verdict.

The [pre-commit hook](docs/video-script.md#commit-guard) blocks any nonzero exit. Developers can bypass it with `--no-verify`.

## What the gate checks

The gate checks declared paths, test edits and previously passing tests. It rejects test-only patches and screens for secrets before writing a receipt. A missing import is inconclusive. Ordinary proofs must fail by assertion on all three base runs. Flaky proofs need at least one failure across 20 seeds. Every patched run must pass.

## Limits

- [Adversarial tests](test/adversarial.test.ts) show that documents in `mekoAnswer` can only appear in `unverifiedGuidance`. Fabricated TAP output with matching exit codes can earn a verified receipt without an assertion. See the [threat model](docs/threat-model.md).
- Use trusted repositories. The runner restricts file access and child processes, but the network stays open. It supports `node:test` without installed dependencies.
- A shell user can bypass sharing controls. Audit can miss truncation or a rebuilt chain. Keep an independent Git history of `.proofmemory/`. Revocation leaves Meko’s copy in place.

## Results and documents

| Where | What |
| --- | --- |
| [`results/benchmark`](results/benchmark/) | Benchmark reports, saved runs and search rankings |
| [`results/transfer`](results/transfer/README.md) | The saved Claude Code and Codex sessions, and what they do not show |
| [`docs/architecture.md`](docs/architecture.md) | The design and how Meko is used |
| [`docs/submission.md`](docs/submission.md) | ContextCon Challenge 1 submission and evidence |
| [`docs/video-script.md`](docs/video-script.md) | Recording checklist, timed narration and live Claude prompt |
| [Demo](docs/site/index.html) and [HTML slides](docs/site/slides.html) | Rebuild both with `node docs/build.ts` |

## Licence

Apache-2.0. See `LICENSE` and `NOTICE`. The files in `src/vendor/` come from [FlakeLedger](https://github.com/loktrishal-05/flakeledger), an earlier project by the same author.
