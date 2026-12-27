# ProofMemory

**Shared memory you can re-run.** Claude Code and Codex share one [Meko](https://mekodata.ai) datapack, and a decision gets in only if its own test fails without the change and passes with it.

Entry for ContextCon (HackerEarth x YugabyteDB), Challenge 1: "One Memory, Every Coding Agent".

## Status

| Part | State |
| --- | --- |
| Proof gate, receipts, audit, branch review, MCP server | Working, covered by `npm test` |
| Sharing and recall through Meko | Written against the live tool schemas. Tested only against a stand-in server, **not yet against hosted Meko** |
| Claude Code to Codex transfer through Meko | Not shown yet |
| Benchmark | Not run, so there are no results to report |

## The idea

Memory tools store what an agent claims. ProofMemory stores a claim together with the test that proved it. That one test is used three times:

1. **Admission.** `submit` runs it without and with the change, in clean checkouts.
2. **Recall.** `recall` runs it again at your commit. A rule that no longer holds there is listed separately and is not returned as a rule.
3. **Review.** `review` runs every proven rule against a branch and cites the receipt that the branch breaks. No model decides the outcome, and deleting the test on the branch does not help, because the receipt carries its own copy.

```mermaid
flowchart LR
  A[Claude Code / Codex] -->|submit_decision| G[Proof gate]
  G -->|every verdict| L[(Receipt ledger)]
  L -->|verified, then a human runs share| M[(Meko datapack)]
  A -->|recall_decisions| R[Recall]
  M -->|which receipts match| R
  L -->|rule text and test| R
  R -->|re-tested at this commit| A
  L --> V[Branch review]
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

## Connect Meko

1. Create an account and a datapack at https://cloud.mekodata.ai.
2. Copy `.env.example` to `.env` and fill in the key and datapack id.
3. Run `node src/cli.ts doctor`. It compares the server's current tools with what ProofMemory sends.
4. Start `claude` and `codex` in this folder and approve the project. To give the agents direct Meko tools as well, sign in with `claude mcp login meko` and `codex mcp login meko`.

If Meko is unavailable, commands fail with exit code 4. There is no local fallback.

## Commands

Run them as `node src/cli.ts <command>` inside a Git repository.

| Command | What it does |
| --- | --- |
| `submit --file decision.json` | Tests a decision and writes a receipt |
| `list`, `show ID` | Lists receipts, or prints one with its evidence and test |
| `share ID --yes` | Puts a verified decision in Meko. Without `--yes` it only shows what would be shared |
| `recall --query TEXT` | Finds shared rules that still hold here |
| `review --base main --head my-branch` | Re-runs proven rules against a branch |
| `revoke ID --reason TEXT` | Stops using a decision |
| `audit` | Checks the receipt chain |
| `doctor` | Checks Node, Git, the test limits and Meko |
| `mcp` | Starts the MCP server: `submit_decision`, `recall_decisions`, `get_receipt` |

A decision file has `ruleKey`, `claim`, `reason`, `paths`, `baseSha` (full commit), `patch` (from `git diff --binary`), `agent` and optionally `flaky`.

Exit codes: 0 ok, 1 error, 2 bad input, 3 rejected or rule broken, 4 Meko unavailable, 5 inconclusive.

## What the gate rejects

- A test that passes without the change, or fails with it.
- Deleted, skipped or isolated tests, and removed assertions or test cases.
- A change that breaks a project test that passed before.
- Files outside the declared paths, links, submodules and protected files.
- Anything that looks like a secret. It is refused before a receipt is written.

A test that fails for another reason, such as a missing import, is **inconclusive**, not proof. Each side runs 3 times, or with 20 recorded `FLAKE_SEED` values for flaky failures.

## Limits

- A receipt proves only what its test checks. That is why a human reads the test before sharing.
- Tests run with Node's permission flags: no writes, no child processes, no reads outside the checkout. The network is **not** blocked, and Node does not promise that these flags stop hostile code. Use only repositories and agents you trust.
- Only `node:test` projects work, and tests cannot use `node_modules`.
- The gate cannot stop an agent that writes to Meko directly, or one with a shell that runs `share` or edits the ledger. Recall ignores the first. `AGENTS.md` forbids the rest.
- A hash chain shows edits, but someone could rewrite the whole file. Commit `.proofmemory/` so Git history keeps an independent copy. Other machines also need that file to recall rules.
- After `revoke`, delete Meko's copy in the portal under Collective Memory. Meko's tools cannot delete a promoted memory.

## Related work

Checking a lesson before reuse is not new. [S-Code](https://arxiv.org/abs/2612.07455) turns an agent's failing-then-passing check into a lesson that is reused after approval. ProofMemory's focus is different: it re-runs the test itself at recall and in branch review, across agents from different vendors, on top of Meko.

## Licence

Apache-2.0. See `LICENSE` and `NOTICE`. The files in `src/vendor/` come from [FlakeLedger](https://github.com/loktrishal-05/flakeledger), an earlier project by the same author.
