# ProofMemory

**ProofMemory can stop a commit that breaks a proven rule.** A memory tool can remind an agent to trim IDs. With the pre-commit hook installed, Git blocks a staged edit that breaks the saved trimming test. `git commit --no-verify` skips the hook.

Claude Code and Codex share decisions through one [Meko](https://mekodata.ai) datapack. ProofMemory keeps each verified decision and its test in a local receipt. The hook works offline.

Entry for ContextCon (HackerEarth x YugabyteDB), Challenge 1: "One Memory, Every Coding Agent".

**[Live demo page](https://loktrishal-05.github.io/proofmemory/)** · [Slides](docs/slides.pdf)

## Status

| Part | State |
| --- | --- |
| Proof gate, receipts, audit, branch review, MCP server | Working, covered by `npm test` |
| Hosted Meko, through an agent's sign-in | Working: datapack, uploaded standards, promoted decisions, search, a decision trace, an artifact, token usage and one self-learning fix ([saved records](results/meko/README.md)) |
| Meko API key (`share`, `standards`, `doctor`, query-based recall) | Built to the live tool answers, but tested only against a stand-in server |
| Codex to Claude Code | Claude searched Meko itself and followed Codex's rule. Existing handlers already followed both rules. |
| Claude Code to Codex | Codex searched Meko itself and followed Claude's rule. Existing handlers already followed both rules. |
| [Benchmark](#benchmark) | The runner put memory text in the prompt. On the original eight tasks, planted bad claims reached prompts in 5 of 8 tasks with ordinary Meko and 0 of 8 with ProofMemory. |

In the [saved sessions](results/transfer/README.md), Claude Code promoted the first two shared receipts before the owner read them. The owner reviewed and accepted both on 28 December 2026. The gate rejected a third because its patch changed only tests.
[`docs/architecture.md`](docs/architecture.md) explains the intended flow.

## Benchmark

**[Round 1](results/benchmark/summary.md)** showed **no gain in rule-following over ordinary Meko**. All 144 runs finished.
Agents followed the rule in 43/48 runs without memory, 48/48 with ordinary Meko and 48/48 with ProofMemory.
Every miss without memory was a Claude run.
Agents could read the Git history, where the decided changes come last.
The saved search rankings show that the gate alone would have let bad claims through on 2 of those 8 tasks.

**[Round 3](results/benchmark/round3-summary.md)** tested all four conditions on five small synthetic tasks with planted conflicts.
The runner put memory text in the prompt. The gate alone let two outdated rules through. ProofMemory re-tested them at recall and excluded both.
Of 120 recorded runs, 108 finished. The [protocol](benchmark/round3.md) matched each task, agent and repeat only when all four conditions finished.

| Followed the rule | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | --- | --- | --- | --- |
| Matched runs (primary) | 6/24 | 18/24 | 21/24 | 24/24 |
| All recorded runs (added after seeing the results) | 10/30 | 18/30 | 21/30 | 30/30 |

The second row counts a missing target file as a failure to follow the rule. All 12 unfinished runs were Codex runs without a target file, six with ordinary Meko and six with gate only. The runner did not save what Codex said.

**[Round 2](results/benchmark/summary.md) is incomplete.** No Codex runs finished. The results cover Claude only, so we draw no conclusion.
Of 48 planned runs, 37 were saved and 20 finished. We matched runs by task, agent and repeat across all three conditions.
Claude followed the rule in 2/4 matched runs without memory, 4/4 with ordinary Meko and 4/4 with ProofMemory.

## The idea

ProofMemory uses the same test at each step.

1. **Admission.** `submit` runs the test in clean checkouts. Verification requires an assertion failure without the change and a pass with it.
2. **Recall.** `recall` replays every shared receipt Meko suggests at your commit. Failed assertions go in `notTrueHere`. Timeouts, missing imports and skipped cases go in `couldNotCheck` with a reason in `why`. Whether those rules hold is unknown.
3. **Review.** `review` checks verified and shared rules on the base commit. It reruns the passing tests on the branch or staged snapshot. Each finding names the receipt. No model decides the outcome. Deleting a test on the branch does not help because the receipt carries its own copy.
4. **Rule repair.** `doctor --rules` checks the rules at one commit. For a failed assertion it prints how to revoke the receipt and submit a replacement with the same `ruleKey`.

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

Meko finds the relevant memories. The rule text always comes from the ledger, so a memory written around the gate is ignored and cannot change a rule.

## Try it

You need Git and Node.js 22.18 or newer. There is nothing to install.

```sh
git clone https://github.com/loktrishal-05/proofmemory
cd proofmemory
npm test
npm run demo
```

The demo uses a temporary repository. It accepts one decision, rejects seven bad ones, catches a branch that breaks the rule, and detects an edited receipt. It does not contact Meko.

To check this clone and enable the guard, run these commands from its root.

```sh
node src/cli.ts doctor --rules
node src/cli.ts review --staged
node src/cli.ts hook install
```

See the [recording steps](docs/video-script.md#commit-guard) for a staged edit that trips the hook.

## Connect Meko

Create an account and a datapack at https://cloud.mekodata.ai. Then use one of these ways, or both. [AGENTS.md](AGENTS.md) tells agents to call `recall_decisions` with `query` first.

**With an API key.** Copy `.env.example` to `.env` and fill in the key and datapack id. Run `node src/cli.ts doctor`, which compares the server's current tools with what ProofMemory sends. Then `share`, `standards` and `recall --query` call Meko directly. With `query` alone, `recall_decisions` searches Meko itself. The agent gets the checked results and approved standards without seeing raw memories. We tested this path only against a stand-in server.

**With the agents' own sign-in, no key.** Start `claude` and `codex` in this folder, approve the project, and sign in with `claude mcp login meko` and `codex mcp login meko`. If Codex says there is no server named `meko`, it does not trust this folder yet. Add `-c mcp_servers.meko.url=https://mcp.mekodata.ai/mcp` to the login command. Tell the agent your datapack id. When recall reports missing credentials, the agent calls `knowledgebase_search`. It sees Meko's raw answer before passing it all as `mekoAnswer` to `recall_decisions`. Read the receipt and test with `share ID`. If you approve, ask your agent to add and promote the printed text, then record it with `share ID --yes --memory-id MEMORY_ID`.

CLI calls to Meko can fail with exit code 4 when Meko is unavailable. There is no local fallback. The hook, review and `doctor --rules` need no Meko connection.

## Commands

Run them as `node src/cli.ts <command>` inside a Git repository.

| Command | What it does |
| --- | --- |
| `submit --file decision.json` | Tests a decision and writes a receipt |
| `list`, `show ID` | Lists receipts, or prints one with its evidence and test |
| `share ID --yes` | Puts a verified decision in Meko. Without `--yes` it only shows what would be shared |
| `share ID --yes --memory-id ID` | Records a decision you promoted through an agent's sign-in |
| `standards FILE...` | Uploads style guides, decision records or API rules to Meko. Requires an API key. |
| `recall --query TEXT [--ref REF]` | Checks shared rules at a branch or commit (default `HEAD`). Returns the first 5 passing rules and first 5 approved standards in search order. `omitted` lists each extra passing receipt's id and why it was left out. `omittedStandards` counts extra standards. |
| `review --base main --head my-branch` | Re-runs proven rules against a branch |
| `review --staged` | Checks the staged snapshot against `HEAD`, ignoring unstaged edits. Prints the usual review JSON and exits 3 for a broken rule. |
| `hook install` | Installs a pre-commit hook in Git's configured hooks directory. If a hook already exists, prints the line to add by hand and leaves the file alone. |
| `revoke ID --reason TEXT` | Stops using a decision |
| `audit` | Checks the receipt chain |
| `doctor` | Checks Node, Git, the test limits and Meko |
| `doctor --rules [--ref REF]` | Replays verified and shared rules offline at `HEAD` or `REF` without changing the ledger. Exits 0 if all hold, 3 if any break, or 5 if checks are inconclusive and none break. |
| `mcp` | Starts the MCP server: `submit_decision`, `recall_decisions`, `get_receipt` |

A decision file has `ruleKey`, `claim`, `reason`, `paths`, `baseSha` (full commit), `patch` (from `git diff --binary`), `agent` and optionally `flaky`.

Exit codes are 0 for success, 1 for an error, 2 for bad input, 3 for rejection or a broken rule, 4 when Meko is unavailable and 5 for an inconclusive result.
`share ID` without `--yes` only previews the decision and also returns 2.

Install the hook after the first commit because `review --staged` needs a `HEAD` to compare against.
The hook blocks the commit on any nonzero exit. A test that passed on `HEAD` but fails, skips cases or cannot run on the staged snapshot is a finding. Tests that did not pass on `HEAD` appear in `notTrueAtBase` and do not by themselves block the commit.
Resolve and stage merge conflicts before reviewing. Resolved merges are compared with the current `HEAD`.
`git commit --no-verify` skips the hook, so keep running branch review in CI.

## What the gate rejects

- A test that passes without the change, or fails with it.
- Deleted, skipped or isolated tests, and removed assertions or test cases.
- A change that breaks a project test that passed before.
- Files outside the declared paths, links, submodules and protected files.
- Anything that looks like a secret or a home folder path. The gate rejects it before writing a receipt.

A test that fails for another reason, such as a missing import, is **inconclusive**, not proof. Each side runs 3 times, or with 20 recorded `FLAKE_SEED` values for flaky failures.

## Limits

- Hostile test code can fake its own test output. A person must read the test before sharing.
- ProofMemory does not verify that standards text supplied by an agent came from Meko.
- Tests run with Node's permission flags: no writes, no child processes, no reads outside the checkout. The network is **not** blocked, and Node does not promise that these flags stop hostile code. Use only repositories and agents you trust.
- Only `node:test` projects work, and tests cannot use `node_modules`.
- The gate cannot stop an agent that writes to Meko directly, or one with a shell that runs `share` or edits the ledger. Recall ignores the first. `AGENTS.md` forbids the rest.
- The hash chain can reveal edits. Removing whole records from the end or rebuilding the chain can go undetected. Commit `.proofmemory/` so Git keeps an independent copy. Other machines also need that file to recall rules.
- After `revoke`, delete Meko's copy in the portal under Collective Memory. Meko's tools cannot delete a promoted memory.

## Results and documents

| Where | What |
| --- | --- |
| [`results/benchmark`](results/benchmark/) | Benchmark reports, saved runs and search rankings |
| [`results/transfer`](results/transfer/README.md) | The saved Claude Code and Codex sessions, and what they do not show |
| [`docs/architecture.md`](docs/architecture.md) | The design and how Meko is used |
| [`docs/submission.md`](docs/submission.md) | ContextCon Challenge 1 submission and evidence |
| [`docs/video-script.md`](docs/video-script.md) | Recording checklist, timed narration and live Claude prompt |
| [`docs/site`](docs/site), [`docs/slides.pdf`](docs/slides.pdf) | The [demo page](https://loktrishal-05.github.io/proofmemory/) and slides |

`node benchmark/run.ts --report` rebuilds both reports from the saved runs, and `node docs/build.ts` rebuilds the page and [HTML slides](docs/site/slides.html). Print the slides to update the PDF. Neither command calls an agent. Running benchmark jobs spends Claude and Codex usage.

## Related work

Checking a lesson before reuse is not new. [S-Code](https://arxiv.org/abs/2612.07455) turns an agent's failing-then-passing check into a lesson that is reused after approval. ProofMemory's focus is different: it re-runs the test itself at recall and in branch review, across agents from different vendors, on top of Meko.

## Licence

Apache-2.0. See `LICENSE` and `NOTICE`. The files in `src/vendor/` come from [FlakeLedger](https://github.com/loktrishal-05/flakeledger), an earlier project by the same author.
