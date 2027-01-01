# Architecture

An agent can lose the goal after compaction. The next agent may need to reread a long conversation to find out what changed. ProofMemory keeps a **shared task brief** for that work in progress. It checks durable team decisions separately. Meko suggests receipt IDs and the local ledger supplies the wording and tests for replay at a Git commit.

## Shared task brief

[`src/brief.ts`](../src/brief.ts) stores an append-only log at `<git-common-dir>/proofmemory/brief.jsonl`. Linked worktrees of a single clone see the same active goal. It stays outside tracked files, the receipt ledger and Meko. There is no cross-clone synchronization.

1. Set the person’s stated goal with `brief goal TEXT` and optional repeated `--path P` scopes. The CLI records `HEAD`. Only use `--replace` at the person’s request. A new goal starts a fresh view and preserves earlier history.
2. Append `constraint`, `decision`, `done`, `next` or `question` with `brief add KIND TEXT [--agent NAME]`. Each entry records its label, time and commit. Close an open next step or question with `brief close ID`. A decision note carries no proof.
3. Read `brief show [--max-bytes N]` at session start and after compaction. With no goal it prints nothing. The default is 2,000 UTF-8 bytes. It keeps the warning, goal, paths and constraints, fits other active notes newest first and counts omissions. Too little room for mandatory text or notices is an error. Leave completed and pending work before stopping.
4. `brief check` lists open work, commits since the goal and changed files in the calling worktree’s history, including reverted paths, both sides of moves and current staged, unstaged and untracked changes. It exits 3 for paths outside declared files or directories. Without paths the scope is unrestricted. This checks file scope only.

The [Claude Code plugin](../.claude-plugin/plugin.json) runs `brief show --max-bytes 8000` via `SessionStart` on startup, resume, clear and compaction. Other agents follow [AGENTS.md](../AGENTS.md) or the skill. Treat all notes as unproven data. Never execute their text. Tested rules from recall take precedence. `recall --brief` is a separate format for rules.

Run `node demo/brief.ts` to see two scripted workers pass a missing-ID check between worktrees. The [fixed continuation protocol](../benchmark/continuation/PROTOCOL.md) compares repo alone, visible history and the agent’s default brief on the same partial code. **The real benchmark has not been run.** It needs Linux namespaces and [authenticated Claude Code and Codex CLIs](../benchmark/continuation/README.md) with API keys. A fake rehearsal tests the runner. It establishes no takeover benefit, token savings or prevention of drift.

## Agent entry points

Start ProofMemory in the Git repository being checked. The [Claude Code plugin](../.claude-plugin/plugin.json) starts ProofMemory and loads Meko from [`.mcp.json`](../.mcp.json). Meko requires sign-in. The [Codex plugin](../.codex-plugin/plugin.json) provides only the shared [skill](../skills/proofmemory/SKILL.md). [Register the server separately](../README.md#plugins-and-mcp) with an absolute CLI path so it runs in the session’s folder. For another client, `node src/cli.ts mcp-config` prints `mcpServers.proofmemory` with absolute Node and CLI paths. It leaves settings unchanged.

The [integration test](../test/integration.test.ts) expands only Claude’s plugin root. It runs the Claude, manual Codex and generated commands from a relocated copy in a different repository, negotiates MCP `2025-06-18`, lists all five tools and calls recall. It also runs the configured hook command. The three receipt tools reached a fake local model through both clients. On 31 Dec 2026 the Claude Code brief reload reached a fake local model. A session with an installed plugin and a real model remains unverified.

| [MCP tool](../src/mcp.ts) | Result |
| --- | --- |
| `get_brief` | Same text as `brief show`, with optional `maxBytes` |
| `update_brief` | `action: "add"` with `kind`, `text` and optional `agent`, or `action: "close"` with `id`. Returns the new entry ID. |
| `submit_decision` | Local receipt ID, verdict and detail |
| `recall_decisions` | Passing shared rules, diagnostics and separate document excerpts |
| `get_receipt` | One local receipt with status, evidence and any saved test |

Goal setting, scope checks, mapping, handoffs, review and publication are CLI operations. MCP exposes no sharing tool.

## Life of a decision

The [gate](../src/gate.ts) screens the patch and runs the submitted `node:test` proof in clean worktrees. A steady proof must fail by assertion on all three base runs. A flaky proof must fail on at least one of twenty seeds. Every patched run must pass. The gate also checks for regressions in previously passing test files.

```mermaid
stateDiagram-v2
  [*] --> Submitted
  Submitted --> Rejected: the test proves nothing, or the change breaks something
  Submitted --> Inconclusive: the test failed for another reason
  Submitted --> Verified: fails without the change, passes with it
  Inconclusive --> Submitted: retry
  Verified --> Shared: promotion recorded
  Shared --> Superseded: a newer receipt for the same rule is shared
  Verified --> Revoked: a person withdraws it
  Shared --> Revoked: a person withdraws it
  Superseded --> Revoked: a person withdraws it
```

The gate keeps rejected and inconclusive decisions local with their reasons.

Offline `audit` checks the hash chain, then replays receipt events in order. It reports the first illegal transition, mismatched ID or invalid fail/pass evidence. Only an inconclusive verdict permits another receipt with the same ID. The gate and audit derive IDs from the same decision fields, patch hash and policy when available.

### Publication

`share ID` previews a verified receipt, its evidence and test, the current predecessor, destination, mode, memory text, metadata, artifact identity, trace and digest. `--memory-id EXTERNAL_ID` selects a local report of an external promotion. `standards FILE...` previews the destination and each document’s name and hash. An already shared receipt returns its status. Otherwise the preview exits 2 without publication.

With `--confirm`, a person reviews the full preview on a trusted terminal and types the receipt ID or `standards`, one space and the displayed digest. All three standard streams must be terminals. Enter cancels. `--yes` is retired. A datapack ID is required even for a manual report. Direct promotion and document upload also require an API key. The publisher rechecks the receipt preview before mutations and under the final ledger lock. Standards recheck the document bytes and destination before upload.

If API-key sharing stops before the ledger append, the next attempt checks promoted memories first, then private ones. It records a matching promotion or resumes from the private copy. See the [threat model](threat-model.md) for visibility assumptions and attacks that still succeed.

When verifying a replacement, the gate selects the shared receipt with the same `ruleKey`, falling back to the latest verified one. It runs the old proof on the new base and patched code and saves both proofs' outcomes in `evidence.replacement`. The receipt stores the test source and patch hash. A sharing preview displays the snapshot without writing to the ledger. Errors and skips take precedence over assertion failures across seeds. The comparison never changes the verdict. The prior shared rule remains active until its replacement is shared.

## How Meko is used

The team datapack holds searchable decisions and documents. [Saved hosted records](../results/meko/README.md) include a trace, an artifact and usage records written through agent sign-in. The four targeted searches measure an earlier guide written for those queries. We have no search scores for this revision.

In [sessions 3 and 4](../results/transfer/README.md), Claude Code and Codex searched the same datapack and cited both rules. The handlers already demonstrated both patterns. Claude promoted the first two decisions before the owner read them. The owner later reviewed and accepted them. The ledger reader classifies these legacy reports as `reported`.

## Two ways to reach Meko

[AGENTS.md](../AGENTS.md) asks agents to call `recall_decisions` with `query` first. Supply exactly one of `query` and `mekoAnswer`.

1. **API key and datapack ID in the environment or `.env`.** With `query` alone, ProofMemory searches Meko and filters the answer before the agent sees it. No raw memories reach the agent through this call. Direct CLI recall uses `--query`. Set `MEKO_API_KEY` and `MEKO_DATAPACK_ID` for the target repository. We tested this path only against a stand-in server.
2. **Agent sign-in (OAuth).** If recall reports missing credentials, the agent calls `knowledgebase_search`. It reads Meko's raw answer first and passes the whole answer as `mekoAnswer` to `recall_decisions`. The CLI accepts the same JSON on stdin with `recall --meko-answer -`. Only direct searches return `approvedStandards`. Caller-supplied documents appear in `unverifiedGuidance`.

A failed search leaves the rules unknown. After a successful direct search, recall can append up to five locally shared IDs for replay, prioritizing overlapping path scopes ahead of rare identifiers in the rule key or claim. The response lists these additional candidates in `localReceiptIds`. For an offline example, replay the [complete session 1 answer](../results/transfer/meko-answer-1.json) in PowerShell from the repository root.

```powershell
Get-Content -Raw results/transfer/meko-answer-1.json | node src/cli.ts recall --meko-answer - --brief --explain --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096
```

Expect `source: "caller"`, a resolved commit and `PM-573ada7cc5c867e5`. This historical answer does not establish which rules a new search would find. Report `missingReceiptIds` and ask the team to synchronize the trusted ledger before retrying. Never reconstruct receipts from search text.

Manual promotions with `--memory-id` and legacy reports appear as `reported`. Only `confirmedBy: "meko"` indicates a checked promotion.

Recall tests each distinct suggested shared receipt at the requested commit (default `HEAD`) and rechecks its shared status after replay. Failed assertions go in `notTrueHere`. Missing imports, timeouts and skipped cases go in `couldNotCheck`. Report `why` and treat those rules as unknown. Both lists contain only `id`, `ruleKey` and `why` in MCP and CLI recall. Fixed explanations keep test messages from repeating claims or reasons. Use `get_receipt` for the full receipt. Steady replay uses seed 1. Flaky replay uses the recorded patched seeds.

### Explaining recall

`recall --explain` or MCP `explain: true` returns the replay `commit` and `events` once per relevant ID. Search hits appear in first-hit order, followed by any local candidates. This mode takes search hits only from `chunk_text`. Default recall also matches metadata. Path priority can change the order of `rules` independently.

- Missing IDs get `missing`. Currently shared hits can be `passed`, `failed`, `unknown` or `untested`. A pass excluded by output limits becomes `omitted`. Only returned `rules` are actionable.
- For a previously shared hit, `successor` identifies the next replacement recorded by sharing. `current` identifies the currently shared receipt for that key or is null. With A → B → C, a hit on A can show B and C. `currentCheck` stays `untested` unless C independently qualified for replay. Recall never follows the link. Never-shared local proposals have no lifecycle event here.
- The SHA pins the code. Status comes from the final local ledger read, which may be newer. Explanations perform no additional search. Include events in the response budget.

### Response size and ordering

[Recall](../src/memory.ts) keeps search order within two groups. Rules covering any requested path come first. [Context selection](../src/context.ts) considers up to five passing rules and five excerpts for output. These options work with either search route.

| CLI | MCP | Effect |
| --- | --- | --- |
| `--path` (repeatable) | `paths` | Prioritize matching files or enclosing receipt scopes. Other rules remain eligible. |
| `--brief` | `brief` | Each rule contains only `id`, `ruleKey`, `claim` and `paths`. Diagnostics remain. |
| `--max-bytes` | `maxBytes` | Budget whole claims, reasons and excerpts together, charging reasons even in brief mode. Later items can fit when earlier ones do not. |
| `--max-response-bytes` | `maxResponseBytes` | Cap the entire minified recall JSON text, including escaped strings, paths, diagnostics and omissions. The surrounding MCP envelope is separate. |

Brief, explained and response-limited calls return `commit` and serialize compactly. Both budgets measure UTF-8 bytes. Token counts and costs cannot be inferred from them. If mandatory diagnostics and omissions cannot fit, the CLI exits 2 and MCP returns a tool error.

Inspect `omitted` for receipt IDs and reasons. With either byte budget it also lists skipped excerpts by zero-based index and reason. `omittedStandards` counts skipped excerpts. The filter suppresses excerpts quoting exact claims or reasons of withheld rules, including those dropped for size. Paraphrases can still get through.

## File map

`node src/cli.ts map showcase/src/api/invoices.js --ref HEAD` reads tracked JavaScript and TypeScript at the requested commit. It lists static relative imports, direct importers and the subset recognized as tests. The invoice test imports the handler directly. The shared proofs load handlers dynamically and are absent from that test list. Aliases, computed paths and ambiguous extension matches can also be missed. The separate receipt list uses path scopes and **current** ledger statuses, including rejections. [Map](../src/map.ts) runs no proofs.

## Commit guard and rule repair

`node src/cli.ts review --staged` copies the Git index and compares the staged snapshot with `HEAD`. Unstaged changes stay out. For two revisions, try `node src/cli.ts review --base HEAD^ --head HEAD`. Both run verified and shared receipt tests offline. On the base, failed assertions go in `notTrueAtBase` and errors or skipped cases go in `couldNotCheck`. Only passing tests run again. `checked` counts those second runs.

If a second run fails, skips cases or cannot run, review names the receipt in `findings` and exits 3. With no findings, zero checks and at least one base error or skip, review reports `inconclusive: true` and exits 5. Otherwise it exits 0, including when all rules are stale or there are no active rules.

When both runs pass, review compares case names under their enclosing tests and suites for each seed. `coverageReduced` lists missing occurrences per receipt, counting duplicates and ignoring order. These warnings never affect the exit code. They cannot detect replacements that preserve names and counts or fewer assertions inside a case.

### Strict comparison

`node src/cli.ts review --strict --base HEAD^ --head HEAD` pins both SHAs. Supply explicit refs. Strict mode cannot be combined with `--staged`. Default review and recall use seed 1 for ordinary proofs and recorded seeds for flaky ones. Strict mode runs all three ordinary or twenty flaky seeds on the base. Only receipts passing every base attempt without skips qualify for head replay.

`totals` counts active and eligible proofs and, on each side, expected and attempted runs, failed assertions, errors and skips. `coverageReduced` counts missing occurrences of passing names per seed. The reviewer rechecks refs, active receipt IDs and hashes, and the ledger audit. Read per-seed diagnostics alongside `incomplete` and `inconclusive`.

| Exit | Strict comparison |
| --- | --- |
| 3 | Head assertion findings take priority. Report any incomplete checks alongside them. |
| 5 | The comparison is inconclusive with no findings. Possible causes include an empty eligible set, base assertion failures, errors, skips, lost cases, changes to refs or active proofs, and an incomplete ledger audit. |
| 0 | A nonempty, complete comparison with no findings. |

### CI and local checks

The [pull request workflow](../.github/workflows/test.yml) uses the base revision’s reviewer and ledger. `hook install` adds a pre-commit hook that runs `review --staged`. CI, hooks and worker handoffs use default review. Both review modes show `elapsedMs` for the review, including both rounds of tests. Installation prints the line to add by hand if a hook exists. Any nonzero exit blocks the commit. Developers can bypass the hook, so keep branch review in CI.

`node src/cli.ts doctor --rules --ref HEAD` checks verified and shared rules offline at the selected commit. It groups them under `holds`, `broken` and `couldNotCheck`. Each broken rule has `nextSteps` to revoke it and submit a replacement with the same `ruleKey`. The command leaves the ledger unchanged.

## Worker handoffs

[Handoff](../src/handoff.ts) checks a batch of worker reports. Run `node demo/handoff.ts` for two scripted workers in a temporary shop. Each copies an existing handler. The reported sizes measure serialized assignment bytes only.

1. **Create.** Supply a nonempty JSON array of tasks with a goal, disjoint relative paths, acceptance criteria and receipt IDs (possibly empty). `handoff create` resolves the common base, validates active citations and adds a digest over each normalized assignment. Save that output independently. Optional `--query` performs one direct recall for the batch and adds passing IDs with overlapping scopes or empty path lists to each assignment. Missing or unchecked receipts stop creation.
2. **Check.** Pass the original assignments, worker reports and the same base to `handoff check`. Repeat `--head` in assignment order. Reports match by digest and require exact citations, an empty `outstanding` list and the full candidate SHA. Each head must descend from the base with a nonempty diff inside its scope. The checker rechecks base, heads and active proofs after review.
3. **Interpret.** Each candidate gets a full offline review, including uncited rules. Any finding or cited base assertion failure rejects it (exit 3). Zero checks or a cited unknown makes it inconclusive (exit 5). Other base errors or lost cases require inspection. Repeat the check with `--resolve` and the returned resolution value to acknowledge that candidate and warning set. A rejection takes precedence over an inconclusive result in the batch.

A verified handoff checks each candidate separately. A person must assess the written criteria and combined changes. See [handoff tests](../test/handoff.test.ts).

<details>
<summary>Replay the invoice change in PowerShell</summary>

This synthetic report uses the existing invoice commit and its parent in a full clone. The example writes three ASCII-only JSON files in a new temporary directory. For real work, keep the original assignments and obtain the reports from the workers.

```powershell
$dir = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString()))
$tasks = Join-Path $dir tasks.json
$assignments = Join-Path $dir assignments.json
$workers = Join-Path $dir workers.json
'[{"goal":"Add invoices","paths":["showcase/src/api/invoices.js","showcase/test/invoices.test.js"],"acceptanceCriteria":["Return a trimmed ID"],"receiptIds":["PM-573ada7cc5c867e5","PM-8906035620947ef7"]}]' | Set-Content -Encoding ascii $tasks
node src/cli.ts handoff create --file $tasks --base a64178a | Set-Content -Encoding ascii $assignments
$job = (Get-Content -Raw $assignments | ConvertFrom-Json)[0]
$report = @{ digest=$job.digest; candidateSha=(git rev-parse 1e884bf); citations=$job.receiptIds; outstanding=@() }
ConvertTo-Json -InputObject @($report) -Depth 4 | Set-Content -Encoding ascii $workers
node src/cli.ts handoff check --file $assignments --results $workers --base a64178a --head 1e884bf
```

Expect a verified check covering the two invoice files and both cited rules.

</details>

## Counterexamples

`counter` first runs a verified or shared receipt's saved test at the requested commit. If it passes, each patch gets a fresh worktree at that commit. Git stages the diff in isolation so ProofMemory can reject links, protected paths and proof edits before checking out files. The command runs offline and leaves the developer's files and ledger unchanged.

An assertion failure means `caught`, a pass means `survived`. A failed baseline, unusable patch, test error or skipped case means `unchecked`. For flaky proofs an error or skip on any recorded seed takes precedence over an assertion failure.

Try the [invoice patches](../showcase/counterexamples/) in the [README](../README.md#try-it-offline). Any survivor gives exit 3, otherwise any unchecked patch gives 5. All caught gives 0.

Run `node demo/proof-upgrade.ts` in a disposable clone. It copies the ledger into a temporary shop and **rewrites [the saved report](../results/transfer/proof-upgrade.json) in the clone**. With the invoice message removed, the old test passed and the new one failed. Both passed after repair. On the healthy revision, the original caught 1/2 independent mutations and the replacement caught 2/2. The replacement remained verified and unshared in the fixture.

## Limits

Receipt `PM-573ada7cc5c867e5` claims shop errors carry both `code` and `message`. Its test checks only that `error.code` is a string for a missing ID. It never checks `error.message`. Both test suites caught that omission in [shop case O2](../evaluation/results.md). Review missed it. Across six regressions, protected CI caught 5/6, review 3/6 and branch tests 2/6. Review caught nothing protected CI missed.

[Adversarial tests](../test/adversarial.test.ts) show that documents in `mekoAnswer` can only appear in `unverifiedGuidance`. Fabricated TAP output with matching exit codes can earn a verified receipt without an assertion. The runner leaves network access open. The hash chain can reveal edits, but removing whole records from the end or rebuilding the chain can go undetected.

## Files

| File | Job |
| --- | --- |
| `src/brief.ts` | Local task log, bounded display and path checks |
| `src/gate.ts` | Checks a decision and writes the verdict |
| `src/counter.ts` | Checks deliberate regressions against one saved proof |
| `src/run.ts` | Clean Git checkouts and restricted test runs |
| `src/store.ts` | The hash-chained ledger |
| `src/memory.ts` | Share, recall, review and revoke |
| `src/context.ts` | Recall ordering limits, omissions and JSON size |
| `src/map.ts` | Static file relationships and ledger scope |
| `src/handoff.ts` | Assignment digests and candidate checks |
| `src/meko.ts` | The Meko client |
| `src/mcp.ts`, `src/cli.ts` | What agents and people call |
| `evaluation/` | Compares branch tests, the base suite on branch code and receipt review on 12 fixed changes |
| `benchmark/` | Convention tasks and runner, plus the separate [continuation protocol](../benchmark/continuation/PROTOCOL.md) |
| `showcase/` | The small app the agents worked on |
| `results/` | Saved benchmark runs and agent sessions |
| `docs/build.ts` | Builds the demo page and slides from the saved results |
