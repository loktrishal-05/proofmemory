# ProofMemory reference

Commands, design and full results. Start with the [README](../README.md).

## What it does

ProofMemory gives coding agents two things:

1. **A shared local task brief** stored across linked worktrees of one Git clone (`internal/brief/brief.go`). It holds the goal, declared file scope, constraints, progress, open steps, and questions. The goal, paths and each displayed note are labeled `[unproven]`.
2. **Proof-checked team decisions** stored in `.proofmemory/ledger.jsonl` (`internal/store/store.go`). A decision is admitted only when its `node:test` proof fails by assertion without the patch and passes with it (`internal/gate/gate.go`). New submissions need a changed JavaScript source module to finish evaluating during the proof, which excludes patches limited to deletions or non-JavaScript changes. A proof can still evaluate a changed module without using it in an assertion. At recall, Meko finds candidate memories and ProofMemory reruns each matching local proof test at the requested commit before returning the rule (`internal/memory/memory.go`). Tested rules take precedence over working notes and document excerpts.

The Go CLI (`cmd/proofmemory/main.go`, `internal/`) is the ProofMemory binary. Local rule discovery, `resume`, and `stats` are built in.

> **Benchmark caveat:** In round 1, ProofMemory cut prompt exposure to planted wrong or outdated claims from `5/8` tasks with ordinary Meko to `0/8` (`results/benchmark/summary.md`). **Round 1 showed no gain over ordinary Meko in rule-following:** both scored `48/48` (`results/benchmark/summary.md`).

## Design

| Area | Go source | What it does |
| --- | --- | --- |
| CLI & env loading | `cmd/proofmemory/main.go`, `internal/cli/cli.go`, `internal/cli/args.go`, `internal/cli/export.go`, `internal/cli/dashboard.go` | Routes commands, enforces interactive TTY confirmation for publishing, writes new redacted JSON exports and HTML dashboards, loads only allowlisted `.env` entries, and clears Git overrides on local and MCP paths. |
| Task brief | `internal/brief/brief.go` | Append-only, hash-chained `<git-common-dir>/proofmemory/brief.jsonl`. Prefixes goal, paths, and displayed notes with `[unproven]`. Supports `--goal ID` / `goalId` guards and retry-safe deduplication after redaction. |
| Offline resume | `internal/brief/resume.go` | `proofmemory resume` and MCP `resume` show the goal, open work, rules replayed at `HEAD`, and changed paths offline (`4,000` UTF-8 bytes default). |
| Opt-in usage stats | `internal/stats/stats.go` | Recording is off unless `PROOFMEMORY_STATS=1` is set in the process environment. Writes command name, byte count, elapsed ms, and SHA-256 of CLI stdout or MCP tool text to `<git-common-dir>/proofmemory/stats.jsonl`. Never stores text, paths, queries, or arguments. |
| Admission gate | `internal/gate/gate.go`, `internal/gate/decision.go`, `internal/gate/changes.go`, `internal/gate/dependencies.go` | Checks schema, redaction, protected paths, symlinks/submodules, deletions, regex-detected test weakening and added constant assertions, and requires the proof to execute a changed JavaScript file; warns in `detail` (advisory only) when a `package.json` change adds a dependency or `npm:` alias one edit from 12 hardcoded names. Runs `3` seeds for steady proofs or `20` for flaky proofs in detached worktrees, and checks repo tests for regressions (`alreadyFailing` files are excluded from blocking). |
| Receipt ledger | `internal/store/store.go`, `internal/store/lock.go`, `internal/ledger/ledger.go`, `internal/cli/signatures.go`, `internal/cli/keyfile_unix.go`, `internal/cli/keyfile_windows.go` | Hash-chained `.proofmemory/ledger.jsonl` with `PM-` + 16-hex SHA-256 IDs, exclusive locking with a five-second refresh (stale after 30 seconds without a refresh), `audit` checks, and optional detached Ed25519 receipt-hash signatures in `.proofmemory/signatures.json`. Only `confirmedBy: "meko"` means verified promotion; manual and legacy `"person"` records read as `"reported"`. |
| Meko client | `internal/meko/meko.go` | HTTP(S) MCP client (`2025-06-18`) for `https://mcp.mekodata.ai/mcp` with `30s` timeout, SSE/JSON parsing, pagination, and tool schema checks (`CheckTools`). Refuses all HTTP redirects (`http.ErrUseLastResponse`). No local search fallback. |
| Recall, review, share, revoke | `internal/memory/memory.go`, `internal/gate/replay.go` | Replays shared proofs at the target commit and rechecks status afterward. Supports direct `query` (plus local discovery), caller `mekoAnswer`, `--explain`, default and `--strict` review, `share`, `share --memory-id`, and local `revoke`. |
| Context packing | `internal/context/context.go` | Caps output at `5` rules and `5` document excerpts, labels an excerpt `approvedStandards` when it matches a substring of a regular, unlinked file of at most 1 MiB in `.proofmemory/standards/` after collapsing whitespace in both, hides excerpts quoting withheld rules verbatim, and enforces `--max-bytes` and `--max-response-bytes` (path ranking is in `internal/memory/memory.go`). |
| Test runner | `internal/run/git.go`, `internal/run/tests.go`, `internal/run/process.go`, `internal/run/limit.go` | Detached Git worktrees (filter drivers off, tracked symlinks refused), no network where the platform allows, `node --permission --allow-fs-read=<dir> --test --test-isolation=none --test-reporter=tap`, filtered env (`FLAKE_SEED`, `NO_COLOR=1`, `PATH`/`Path`, `SystemRoot`, `TEMP`, `TMP`), `60s` timeout, `8 MiB` output cap, batch parallelism `4`, and process-tree kill (Windows Job Objects, Unix process groups). |
| Counterexamples | `internal/counter/counter.go` | Stages each patch in an isolated temporary Git object directory (`GIT_OBJECT_DIRECTORY` + `GIT_ALTERNATE_OBJECT_DIRECTORIES`), rejects unsafe/protected paths and proof-test edits, and reports `caught`, `survived`, or `unchecked`. |
| Static map | `internal/codemap/map.go` | Reads JS/TS blobs at `--ref` to list static relative imports, importers, direct test importers, and ledger receipts by path (no replay). |
| Handoffs | `internal/handoff/handoff.go` | Digest-bound disjoint worker tasks (`handoff create`) and candidate checks (`handoff check`) with default `review` per candidate and optional `--resolve TOKEN`. |
| MCP server | `internal/mcp/mcp.go` | Stdio JSON-RPC 2.0 (`2025-06-18`, `proofmemory 0.1.0`) exposing `submit_decision`, `recall_decisions`, `get_receipt`, `get_brief`, `update_brief`, and `resume`. |
| Security helpers | `internal/security/redact.go`, `internal/security/assignments.go`, `internal/safepath/path.go`, `internal/safepath/links_unix.go`, `internal/safepath/links_windows.go` | Redacts env secrets (plus URI, base64, JSON-escaped variants), tokens, auth headers, PEM keys, URL credentials, home paths, sensitive assignments, and high-entropy values. `safepath` blocks `..`, symlinks/reparse points, and hard links; `Open` refuses `O_TRUNC` and opens via `os.OpenRoot`. |

### Search routes and local discovery

| Route | Setup | Excerpts field | Notes |
| --- | --- | --- | --- |
| Direct search (`query` / `--query`) | Set `MEKO_API_KEY` and `MEKO_DATAPACK_ID` in the environment or `.env`. | Based on local text match | ProofMemory calls Meko `knowledgebase_search` (`limit: 20`) and filters the result before the agent sees it. One live run is recorded in `results/publish/`. |
| Agent sign-in (`mekoAnswer` / `--meko-answer -`) | Connect the client to `https://mcp.mekodata.ai/mcp` and sign in. | Based on local text match | The agent sees raw Meko results first and passes the entire JSON unchanged. Saved files under `results/transfer/` predate the `unverifiedGuidance` field name. |

After a **successful direct search** (`source: "meko"`), if Meko's hits miss a locally `shared` receipt, ProofMemory appends up to `5` extra shared receipts (`localReceiptIds`) for replay (`internal/memory/memory.go`):

1. Shared receipts whose declared `paths` overlap any requested `--path` / `paths` (root `.` matches only an explicit `.`).
2. Shared receipts containing a case-insensitive identifier (`[A-Za-z_][A-Za-z0-9_]{4,}`, 5+ characters) from `query` that appears in `ruleKey + " " + claim` of only one shared receipt. One plain word is not enough: the identifier must be written as a code name (`tenant_id`, `tenantId`) in the query or the rule, or the query must share two such words with it. A query holding a shared rule's full key (`shop.trimmed-ids`) also adds it.

No local fallback runs when Meko is unreachable or credentials are missing.

### Security details

- **Redaction:** Proof failure details are redacted before truncation. `submit` rejects decisions that change under redaction (including home paths). `share` rejects publications whose canonical fields change under redaction. `standards` checks every file's UTF-8 text (exit `2`, prints the basename only when it passes redaction) plus `mode`, `datapackId`, and filenames during preview, and rechecks the re-read file contents before upload. `brief` redacts entries before saving and scrubs commit subjects and file paths in `brief check` and `resume`. `export` and `dashboard` also redact secret-named values from each repository's `.env` (best-effort; `dashboard` escapes HTML and omits tests, reasons and details).
- **`.env` allowlist:** Only keys starting with `MEKO_` or matching secret-named variables (`security.EnvironmentSecrets`) are loaded from repo `.env` (`internal/cli/args.go`), and linked `.env` files are refused. `GIT_*` and `NODE_*` are blocked, and all other keys (including `PROOFMEMORY_PUB` and `PROOFMEMORY_STATS`) are ignored. Existing environment variables win. `hook`, `--staged`, `doctor --rules`, `mcp-config`, `resume`, `stats`, `export`, `dashboard`, `keygen`, `sign`, `audit --signatures`, `counter`, `map`, `brief show`, `brief check`, and `handoff` without `create --query` skip `.env` loading (plain `audit` still loads `.env` and does not clear Git overrides). On `mcp`, `.env` loading is deferred until a tool other than `resume` runs.
- **Git overrides:** `clearGitOverrides()` unsets `GIT_INDEX_FILE`, `GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_CONFIG*`, `GIT_OBJECT_DIRECTORY`, and `GIT_ALTERNATE_OBJECT_DIRECTORIES` on local commands and `mcp` (and again after loading `.env` for brief writes and `mcp`).
- **No redirects:** The Meko HTTP client sets `CheckRedirect` to `http.ErrUseLastResponse`, refusing all redirects so bodies and headers are never forwarded.
- **Safer proof and local paths:** `brief.jsonl` and `stats.jsonl` sit inside `<git-common-dir>/proofmemory/` and refuse trackable checkout directories (unless under `.git`), symlinks, Windows reparse points, and hard links. Admission checks changed entries for symlinks and submodules. The Go proof writer uses `safepath.SafePath` and rejects protected paths (`.proofmemory`, `.git*`, `node_modules`), backslashes and leading-dash segments. `export` and `dashboard` write new files via `safepath.Open` with `O_EXCL` (checkout paths allowed). `keygen` checks both key paths with `safepath.Check`, rejects a private key inside the repo root, and creates new files with mode `0600` (owner-only DACL on Windows), while `sign` and `audit --signatures` open key files and `signatures.json` via `safepath.Open` (and `sign` refuses a private key inside the checkout or with group/other permission bits on Unix).

## Architecture

```mermaid
flowchart TB
  subgraph Clients["Agents & Maintainers"]
    Claude["Claude Code (.claude-plugin/plugin.json)"]
    Codex["Codex (.codex-plugin/plugin.json)"]
    Other["Other MCP or Shell Clients"]
    Human["Maintainer (trusted TTY)"]
  end

  subgraph Entry["Entry Points"]
    CLI["proofmemory CLI (internal/cli)"]
    MCP["proofmemory mcp (internal/mcp)"]
    Hook["SessionStart: brief show --max-bytes 8000"]
  end

  subgraph Core["Core Packages (internal/)"]
    Brief["brief (notes, goal IDs, resume)"]
    Gate["gate (admission & diff checks)"]
    Mem["memory (recall, local discovery, review, share, revoke)"]
    Ctx["context (sort, caps, byte budgets)"]
    Tools["counter, codemap, handoff"]
    Stats["stats (PROOFMEMORY_STATS=1)"]
    Sec["security & safepath (redaction, link guards)"]
  end

  subgraph Local["Local Execution & Files"]
    Run["run (detached worktrees, node --permission, node:test)"]
    Ledger[".proofmemory/ledger.jsonl (+ optional signatures.json)"]
    Common["<git-common-dir>/proofmemory/ (brief.jsonl, stats.jsonl)"]
  end

  subgraph Remote["Hosted Meko (https://mcp.mekodata.ai/mcp)"]
    MekoClient["internal/meko (no redirects, no fallback)"]
    MekoOAuth["Meko MCP server (OAuth)"]
  end

  Claude --> Hook --> CLI
  Claude --> MCP
  Claude -. "OAuth knowledgebase_search" .-> MekoOAuth
  Codex --> MCP
  Codex -. "OAuth knowledgebase_search" .-> MekoOAuth
  Other --> CLI
  Other --> MCP
  Human -- "share --confirm / standards --confirm" --> CLI

  CLI --> Brief
  CLI --> Gate
  CLI --> Mem
  CLI --> Tools
  CLI --> Stats
  MCP --> Brief
  MCP --> Gate
  MCP --> Mem
  MCP --> Stats

  Mem --> Ctx
  Mem --> MekoClient --> Remote
  Gate --> Run
  Mem --> Run
  Brief --> Run
  Tools --> Run
  Tools --> Mem

  Brief --> Sec --> Common
  Stats --> Sec --> Common
  Gate --> Sec --> Ledger
  Mem --> Sec --> Ledger
```

## Workflow

```mermaid
sequenceDiagram
  participant A as Proposing agent
  participant P as ProofMemory (CLI / MCP)
  participant H as Maintainer (TTY)
  participant M as Meko
  participant B as Next agent

  Note over A,B: Optional local task brief (brief goal / add / show / check / resume) — never sent to Meko
  A->>P: submit_decision / submit (claim, reason, paths, baseSha, patch + node:test)
  P->>P: Redact-check, apply patch in detached worktrees, run proof & repo suite
  P-->>A: Return id, verdict, detail (stored in .proofmemory/ledger.jsonl)

  opt Maintainer publishes a verified receipt (CLI only)
    H->>P: proofmemory share ID (preview, exit 2)
    H->>P: proofmemory share ID --confirm (types "ID digest" at TTY)
    P->>M: PutArtifact, AddMemory, AddTrace, Promote, verify via memory_get_all
    P->>P: Record shared event (confirmedBy: "meko")
  end

  B->>P: recall_decisions (query or full mekoAnswer, ref, paths, budgets)
  opt Direct API-key route
    P->>M: knowledgebase_search (limit 20, no redirects)
    M-->>P: Candidate hits and documents
    P->>P: Add up to 5 local shared rules on path overlap or rare identifier
  end
  P->>P: Replay each matching shared receipt at pinned commit, recheck ledger
  P-->>B: rules, notTrueHere, couldNotCheck, missingReceiptIds, localReceiptIds, excerpts
```

### Receipt lifecycle

```mermaid
stateDiagram-v2
  [*] --> Submitted
  Submitted --> Rejected: Policy violation, test-only patch, skipped case, or ineffective proof
  Submitted --> Inconclusive: Runner error, timeout, or no tests ran
  Inconclusive --> Submitted: Retry
  Submitted --> Verified: Fails by assertion on base, passes with patch, no regression
  Verified --> Shared: share --confirm (confirmedBy "meko" or "reported")
  Shared --> Superseded: Newer receipt with same ruleKey is shared
  Verified --> Revoked: revoke ID --reason TEXT
  Shared --> Revoked: revoke ID --reason TEXT
  Superseded --> Revoked: revoke ID --reason TEXT
  Rejected --> Revoked: revoke ID --reason TEXT
  Inconclusive --> Revoked: revoke ID --reason TEXT
```

### Common commands

Run `proofmemory --help` for the exact flag list.

| Command | Purpose |
| --- | --- |
| `brief goal TEXT [--path P]... [--replace]` | Set the task goal at `HEAD` and print its `B-...` goal ID. CLI only. |
| `brief add KIND TEXT [--agent NAME] [--goal ID]` | Append `constraint`, `decision`, `done`, `next`, or `question` (1,024 chars max, `agent` 80 max, entry 2,048 bytes max). `--goal ID` fails (exit `3`) if the goal changed. Identical retries of an active note (same kind, text, agent after redaction) return its existing ID; closed notes may be re-added. |
| `brief close ID [--goal ID]` | Close an open `next` or `question`. `--goal ID` fails (exit `3`) if the goal changed. Identical retries in the same goal return the existing close ID. |
| `brief show [--max-bytes N]` | Default `2,000` UTF-8 bytes. Silent with no goal or outside Git. Labels goal, paths, and notes `[unproven]`. Keeps notices, goal, paths, and constraints, then open `next`/`question`, then `decision`/`done` (newest first in each group), skipping oversized notes so smaller ones fit. |
| `brief check` | Show `[unproven]` goal, paths, constraints, open work, commits, and changed files (including uncommitted and reverted paths). Exit `3` for paths outside declared scope. CLI only. |
| `resume [--since REF] [--max-bytes N]` | Offline summary of goal, open work, rules replayed at `HEAD`, and changed paths (default `4,000` UTF-8 bytes). `--since` changes the diff cursor and turns off scope tags. Dirty tree, no active proofs, unknown proof result, or ledger/`HEAD` drift gives exit `5` (`3` if a rule also failed at `HEAD`). |
| `stats` | Print local usage totals as JSON. Recording requires `PROOFMEMORY_STATS=1` in the process environment. Lines without a trailing newline are skipped; `null` hashes never count as repeated. |
| `export --out FILE` | Write a new redacted JSON bundle of receipts and current status (without signatures), redacting secret-named values from the repo's `.env`. Checks the hash chain only and refuses existing files or a linked `.env`. |
| `dashboard --out FILE.html [--repo PATH]...` | Write a new static HTML report with receipt counts, receipt tables, and available local usage stats (defaults to the current repo), redacting secret-named values from each repo's `.env`. Checks the hash chain only and refuses existing files or a linked `.env`. |
| `submit --file decision.json` | Run the admission gate and write a receipt. Its `detail` warns (never blocks) when a new `package.json` dependency or `npm:` alias is one edit from 12 hardcoded popular names such as `react` or `lodash`. |
| `list` · `show ID` | List receipt statuses or inspect one receipt with evidence and test. |
| `recall (--query TEXT \| --meko-answer -) [...]` | Replay matching shared receipts at `--ref` (default `HEAD`). Flags: `--path`, `--brief`, `--explain`, `--max-bytes`, `--max-response-bytes`. |
| `review --base REF --head REF [--strict]` | Offline replay of active (`verified` + `shared`) receipts. Default uses seed `1` for steady proofs; `--strict` checks all `3`/`20` seeds, `totals`, `incomplete`, and `inconclusive`. |
| `review --staged` | Compare the Git index snapshot against `HEAD`. |
| `counter ID --patch FILE... [--ref REF]` | Test regression patches against a saved proof (`caught`, `survived`, `unchecked`). |
| `map FILE [--ref REF]` | List static JS/TS imports, importers, direct test importers, and ledger receipts by path. |
| `handoff create` · `handoff check` | Build digest-bound disjoint assignments (`--file`, optional `--base`, `--query`) and verify worker reports (`--file`, `--results`, repeated `--head`, optional `--base`, `--resolve`). |
| `hook install` | Create `hooks/pre-commit` running `review --staged` (preserves an existing hook and prints the line to add). |
| `share ID [--memory-id ID] [--confirm]` | Preview (exit `2`) or promote on a trusted TTY (`--confirm`). `--yes` is retired. |
| `standards FILE... [--confirm]` | Preview (exit `2`) or upload maintainer documents on a trusted TTY after secret checks. Copies each successfully uploaded file to `.proofmemory/standards/`. Files must be at most 1 MiB. |
| `revoke ID --reason TEXT` | Mark a receipt `revoked` locally (remote Meko copies stay until deleted manually). |
| `audit` | Check ledger hash chain, transitions, recomputed IDs, and per-seed evidence. |
| `keygen --key ../private.key --pub ../public.key` · `sign ID --key ../private.key` · `audit --signatures --pub ../public.key` | Create new unencrypted Ed25519 keys (private key outside the repo root; mode `0600` or owner-only DACL on Windows), sign one receipt's ledger `hash` in `.proofmemory/signatures.json`, then require every current receipt ID (and no extra IDs) to verify with the trusted `--pub` file. Signing and verification refuse linked key files, and signing refuses a private key inside the checkout or with group/other access on Unix; signatures cover receipt hashes only, not `shared`, `superseded`, `revoked`, `confirmedBy`, `successor` or `note` events. |
| `doctor [--rules [--ref REF]]` | Probe Node, repo, ledger, live `--permission` limits, network state (`blocked` or `open`), and Meko (`4` if Meko fails); or replay active rules offline with `--rules`. |
| `mcp-config` · `mcp` | Print stdio MCP config or start the MCP server. |

### Exit codes

| Exit | Meaning |
| --- | --- |
| `0` | Success (in default `review`, inspect `checked`; in `--strict`, requires a nonempty complete clean run). |
| `1` | Error or failed `audit` / local `doctor` check. |
| `2` | Invalid input, publication preview, or cancelled confirmation. |
| `3` | Rejected decision, broken rule, goal mismatch, review finding (takes priority over `5` in `--strict` and `resume`), surviving patch, or path outside brief scope. |
| `4` | Meko unavailable or credentials missing. |
| `5` | Inconclusive (test errors/skips, dirty tree/no active proofs/unknown result/drift in `resume`, empty eligible set in `--strict`, or unchecked patch when none survived). |

## Install

Requires **Git 2.31+**, **Go 1.27+** ([`go.mod`](../go.mod), no third-party Go modules), and **Node.js 22.18+** ([`package.json`](../package.json)) to run `node:test` proofs.

```sh
go install github.com/loktrishal-05/proofmemory/cmd/proofmemory@latest
```

From a local clone, run `go install ./cmd/proofmemory` instead. Make sure Go's bin directory (`go env GOBIN`, or `bin` inside `go env GOPATH`) is on `PATH`. On Windows this creates `proofmemory.exe`.

The scripted demos in the video are a second program, run from a clone with `go run ./cmd/proofmemory-demo gate` (or `brief`, `handoff`, `upgrade`, `story`). `go install ./cmd/proofmemory-demo` installs it as `proofmemory-demo`. The offline shop evaluation is a third program: `go run ./cmd/proofmemory-eval [--write]` (`go test ./cmd/proofmemory-eval`).

### Offline checks (no Meko credentials needed)

Run from a clone of this repository:

```sh
proofmemory audit
proofmemory doctor --rules --ref HEAD
proofmemory resume
proofmemory map showcase/src/api/invoices.js --ref HEAD
proofmemory counter PM-4f3ded38e823f97f --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

- Use `doctor --rules` offline. Plain `doctor` contacts Meko when credentials are configured and exits `4` if credentials are missing and local checks pass.
- `counter` catches both patches. The replaced proof `PM-573ada7cc5c867e5` missed `remove-message.patch` (`results/transfer/proof-upgrade.json`).
- The saved answer below names that replaced rule, so recall now returns no rules and reports it as `superseded` with its successor.
- Replay a saved Meko search answer in PowerShell:

```powershell
Get-Content -Raw results/transfer/meko-answer-1.json | proofmemory recall --meko-answer - --brief --explain --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096
```

On macOS or Linux:

```sh
proofmemory recall --meko-answer - --brief --explain --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096 < results/transfer/meko-answer-1.json
```

The saved answer predates `document_id` on document excerpts. Expect `ignoredWithoutReceipt: 2` and an empty `unverifiedGuidance` array.

### Task brief example (PowerShell)

A clone keeps its goal. To run this again, add `--replace` to the first command.

```powershell
$goal = proofmemory brief goal "Check order errors" --path showcase/src/api --path showcase/test
proofmemory brief add constraint "Keep existing HTTP status codes" --goal $goal
proofmemory brief add done "Located the order handler" --agent A --goal $goal
$step = proofmemory brief add next "Check missing IDs" --agent A --goal $goal
proofmemory brief show
proofmemory brief check
proofmemory brief close $step --goal $goal
```

### Optional Meko credentials (`.env`)

Copy [`.env.example`](../.env.example) to `.env` in the target repository to use direct search (`MEKO_API_KEY` and `MEKO_DATAPACK_ID`). Never commit `.env`. To collect usage stats, set `PROOFMEMORY_STATS=1` in the shell or MCP server environment (`.env` ignores it).

## Plugin setup

Install `proofmemory` and put it on `PATH` first. Both plugins share [`skills/proofmemory/SKILL.md`](../skills/proofmemory/SKILL.md).

### Claude Code

Run from a clone of this repository (the trailing slash is required):

```sh
claude plugin marketplace add ./
claude plugin install proofmemory@proofmemory-local
```

[`.claude-plugin/plugin.json`](../.claude-plugin/plugin.json) registers `proofmemory mcp` and a `SessionStart` hook (`startup|resume|clear|compact`) running `proofmemory brief show --max-bytes 8000`. In this repository root, [`.mcp.json`](../.mcp.json) also defines the `meko` HTTP server (`https://mcp.mekodata.ai/mcp`, requires sign-in) and `proofmemory`.

### Codex

Run from the same clone:

```sh
codex plugin marketplace add .
codex plugin add proofmemory@proofmemory-local
codex mcp add proofmemory -- proofmemory mcp
```

[`.codex-plugin/plugin.json`](../.codex-plugin/plugin.json) installs only the skill, so register `proofmemory mcp` separately. In this clone, [`.codex/config.toml`](../.codex/config.toml) declares both `meko` (sign in with `codex mcp login meko`) and `proofmemory` when the project is trusted.

### Other agents

```sh
proofmemory mcp-config
```

Copy the printed `mcpServers.proofmemory` entry (absolute executable path and `["mcp"]`) into your client's stdio MCP config.

> A Go test (`test/parity/plugin_test.go`) checks the plugin manifests, shared skill, hook command and the `proofmemory` MCP server launch together (not the `meko` entry). [Sessions on 2 January](../results/plugin/README.md) ran both plugins, installed from the local marketplace, with real models.

## MCP tools

`proofmemory mcp` (`internal/mcp/mcp.go`) serves JSON-RPC 2.0 over stdio (`protocolVersion: "2025-06-18"`, `serverInfo: { "name": "proofmemory", "version": "0.1.0" }`).

| Tool | Arguments | Behavior |
| --- | --- | --- |
| `submit_decision` | `ruleKey`, `claim`, `reason`, `paths`, `baseSha`, `patch`, `agent`, optional `flaky` | Runs the admission gate and returns `{ id, verdict, detail }`. Never shares. |
| `recall_decisions` | Exactly one of `query` or `mekoAnswer`; optional `ref`, `paths`, `maxBytes`, `brief`, `explain`, `maxResponseBytes` | Replays matching shared proofs at `ref` (default `HEAD`). Direct `query` may append up to `5` `localReceiptIds`. |
| `get_receipt` | `id` (`PM-...`, only key) | Returns `{ receipt, status, confirmedBy?, successor? }`. |
| `get_brief` | optional `maxBytes` (default `2000`) | Same text as `brief show`. |
| `update_brief` | `action: "add"` (`kind`, `text`, optional `agent`, optional `goalId`) or `action: "close"` (`id`, optional `goalId`) | Adds or closes a note, returning the `B-...` ID (existing ID on identical retry of an active note or close in the current goal). Fails with `isError: true` if `goalId` does not match. |
| `resume` | optional `since`, optional `maxBytes` (default `4000`) | Offline goal, open work, rules replayed at `HEAD`, and changed paths. Skips `.env` loading. Returns `isError: false` even when the report says `broken`, `unverified`, or `inconclusive` (errors return `isError: true`). |

CLI-only operations (not exposed via MCP): `list`, `export`, `dashboard`, `brief goal`, `brief check`, `stats`, `share`, `standards`, `revoke`, `review`, `map`, `counter`, `handoff`, `keygen`, `sign`, `audit` (including `--signatures`), `doctor`, `hook install`, and `mcp-config`.

## Test proof

Run `go test ./internal/gate -run TestShowcaseProofs` to submit the [coding convention and response contract examples](../showcase/README.md) in a temporary repository.

The transfer, hosted Meko and benchmark figures come from `results/`. The shop evaluation uses [its own saved results](../evaluation/results.md).

### Cross-agent transfer and gate rejection (`results/transfer/`)

| File | Result |
| --- | --- |
| [`results/transfer/1-codex-uses-claude-rule.json`](../results/transfer/1-codex-uses-claude-rule.json) | Codex received a saved search (`count: 3`), wrote `refunds.js`, and cited `PM-573ada7cc5c867e5` (`1` rule returned; `211666` input tokens, `193653` cached, `600` output). |
| [`results/transfer/2-codex-submits-two-decisions.json`](../results/transfer/2-codex-submits-two-decisions.json) | `PM-8906035620947ef7` (`shop.trimmed-ids`) verified (`3` seeds failed before, `3` passed after; `suiteFiles: 6`, `3` `alreadyFailing`: `test/cli.test.ts`, `test/gate.test.ts`, `test/memory.test.ts`). Test-only `PM-c5fa2f38619dd5d4` (`shop.fast-handlers`) rejected (`639364` input tokens, `614205` cached, `2636` output). |
| [`results/transfer/3-claude-uses-codex-rule.json`](../results/transfer/3-claude-uses-codex-rule.json) | Claude searched hosted Meko (`count: 4`), wrote `customers.js`, and cited both receipts (`16` input, `104440` cache read, `21331` cache creation, `3235` output). |
| [`results/transfer/4-codex-searches-meko-itself.json`](../results/transfer/4-codex-searches-meko-itself.json) | Codex searched hosted Meko (`count: 3`), wrote `invoices.js`, and cited both receipts (`171221` input, `159450` cached, `812` output; final message reports `20` shop tests passed). |
| [`results/transfer/review-of-invoices.json`](../results/transfer/review-of-invoices.json) | `checked: 2`, `0` findings, `0` `notTrueAtBase`. |
| [`results/transfer/review-of-bad-branch.json`](../results/transfer/review-of-bad-branch.json) | `checked: 2`, `2` findings (`PM-573ada7cc5c867e5`, `PM-8906035620947ef7`), `0` `notTrueAtBase`. |
| [`results/transfer/proof-upgrade.json`](../results/transfer/proof-upgrade.json) | On `2` mutations: original `PM-573ada7cc5c867e5` (`shared`) caught `1` (missed `remove-message.patch`); replacement `PM-2dec9253d1406fa5` (`verified`, unshared) caught `2`. |

Caveats from [`results/transfer/README.md`](../results/transfer/README.md): existing endpoints already followed both conventions, so these sessions cannot isolate whether memory changed the code. The first two promotions happened before human review and still store `confirmedBy: "person"` (the owner accepted both on 28 December 2026); the ledger reader treats them as `"reported"`. Saved outputs stay as written: they predate the `unverifiedGuidance` field name (still printing `approvedStandards`), and `2-codex-submits-two-decisions.json` keeps the historical `alreadyFailing` filenames (`test/cli.test.ts`, `test/gate.test.ts`, `test/memory.test.ts`) from before TypeScript deletion.

### Hosted Meko records (`results/meko/`)

- [`results/meko/records.json`](../results/meko/records.json): read back `collectiveMemories: 2`, `knowledgeBaseFiles: 3`, `learningsAwaitingADecision: 1`, `1` decision trace, and `1` artifact (`review-of-bad-branch.json`). The rejected claim `PM-c5fa2f38619dd5d4` was absent from promoted and listed project memories. Two token-usage rows returned `recorded: true` but were not read back (`211666`/`600` and `125787`/`3235`). Written via agent sign-in, not `proofmemory share` ([`results/meko/README.md`](../results/meko/README.md)).
- [`results/meko/self-learning-before.json`](../results/meko/self-learning-before.json) → [`results/meko/self-learning-after.json`](../results/meko/self-learning-after.json): across `4` targeted queries, high-confidence matches rose from `0` (scores `0.1795`, `0.2494`, `0.6992`, `0.4172`) to `3` high and `1` mid (scores `0.7436`, `0.8377`, `0.7625`, `0.8048`) after uploading a guide written for those questions. This checks the upload/re-score loop, not general search quality.

### Benchmark (`results/benchmark/`)

All benchmark tasks are small and synthetic with planted conflicts. The runner put memory text in prompts instead of having agents search Meko; search and replay costs are excluded. The saved report files under `results/benchmark/` are kept as written from those historical runs (for example, `summary.md` retains its original header naming the former TypeScript report script).

#### Bad-claim exposure in round 1 ([`results/benchmark/summary.md`](../results/benchmark/summary.md))

Planted wrong or outdated claims reached prompts on `5/8` tasks with ordinary Meko, `2/8` for gate-only (estimated from saved rankings in [`results/benchmark/meko-order.json`](../results/benchmark/meko-order.json), no gate-only agent runs), and `0/8` with Meko + ProofMemory. **Round 1 showed no gain over ordinary Meko in rule-following:** both scored `48/48` ([`results/benchmark/summary.md`](../results/benchmark/summary.md)).

#### Round 1 — `144/144` finished ([`results/benchmark/summary.md`](../results/benchmark/summary.md))

| Metric | No memory | Ordinary Meko | Meko + ProofMemory |
| --- | ---: | ---: | ---: |
| Rule-following (All & Matched) | `43/48` | `48/48` | `48/48` |
| Claude / Codex | `19/24` / `24/24` | `24/24` / `24/24` | `24/24` / `24/24` |
| Code works | `48/48` | `48/48` | `48/48` |
| Avg seconds / run | `29` | `21` | `21` |
| Avg input tokens (incl. cached) | `70062` | `62057` | `57186` |
| Avg output tokens | `1027` | `665` | `552` |

Agents could inspect Git history, where the decided changes appeared last.

#### Round 2 — incomplete ([`results/benchmark/summary.md`](../results/benchmark/summary.md))

Only `20` of `37` saved runs finished (`17` unfinished), with no finished Codex runs (`3/7` no memory, `5/7` ordinary Meko, `6/6` Meko + ProofMemory; matched `2/4`, `4/4`, `4/4`). No conclusion.

#### Round 3 — `109/120` finished ([`results/benchmark/round3-summary.md`](../results/benchmark/round3-summary.md))

Each fresh clone had one initial commit and one example of each style. All `11` unfinished runs are Codex runs with no target file (`6` ordinary Meko, `5` gate only; agent output was not saved). The `12` runs unfinished on 29 December were retried once on 2 January with codex-cli `0.180.0` and the current Go code; `1` finished. Reminder: in round 1, bad-claim exposure dropped from `5/8` to `0/8`, yet **round 1 showed no gain over ordinary Meko in rule-following** (`48/48` vs `48/48`, [`results/benchmark/summary.md`](../results/benchmark/summary.md)).

| Group | No memory | Ordinary Meko | Gate only | Meko + ProofMemory |
| --- | ---: | ---: | ---: | ---: |
| Matched runs (primary) | `6/24` | `18/24` | `21/24` | `24/24` |
| Matched — Claude / Codex | `3/15` / `3/9` | `9/15` / `9/9` | `12/15` / `9/9` | `15/15` / `9/9` |
| Matched — `times` / `retries` (stale rules) | `0/3` / `0/3` | `0/3` / `0/3` | `3/3` / `0/3` | `3/3` / `3/3` |
| All finished (unmatched) | `10/30` | `18/24` | `22/25` | `30/30` |
| All recorded, missing file = fail (post-hoc) | `10/30` | `18/30` | `22/30` | `30/30` |
| Code works (finished runs) | `30/30` | `24/24` | `25/25` | `30/30` |
| Avg seconds / finished run | `21` | `17` | `16` | `17` |
| Avg input tokens (incl. cached) | `65981` | `50844` | `49611` | `52343` |
| Avg output tokens | `880` | `756` | `640` | `471` |

Matched wins/ties/losses for Meko + ProofMemory: vs no memory `18`/`6`/`0`; vs ordinary Meko `6`/`18`/`0`; vs gate only `3`/`21`/`0`. All `3` matched wins over gate only came from Claude on `retries`; Codex had no complete sets for `times` or `retries`.

#### Round 4 — outdated rules only, `66/72` finished ([`results/benchmark/round4-summary.md`](../results/benchmark/round4-summary.md))

Four tasks not used before, each with a rule that was proven and then replaced, under a [protocol](../benchmark/round4.md) merged before the runs. It tests only the case ProofMemory targets. There is no gate-only condition, because every claim had passed the gate.

| All recorded runs | No memory | Ordinary Meko | Meko + ProofMemory |
| --- | ---: | ---: | ---: |
| Followed the current rule | `20/24` | `15/24` | `24/24` |
| `money` / `pages` / `status` / `ids` | `3/6` / `6/6` / `5/6` / `6/6` | `0/6` / `6/6` / `6/6` / `3/6` | `6/6` / `6/6` / `6/6` / `6/6` |
| Wrote a file that broke the rule | `4` | `3` | `0` |
| Wrote no file | `0` | `6` | `0` |
| Finished runs only | `20/24` | `15/18` | `24/24` |

The [same 72 runs repeated on the hardened release](../results/benchmark/round4-repeat-summary.md), with unchanged prompts, gave no memory `22/24`, ordinary Meko `14/24` and ProofMemory `24/24`. The figures below are the first run.

Two of the four tasks showed no difference between ordinary Meko and ProofMemory. All `6` runs with no file are `money` with ordinary Meko. The runner did not save what the agents said. In a separate repeat, Codex stopped to ask which note to use, and Claude used the current rule with a warning. So a missing file is not evidence that an agent would have followed the old rule. Separate from this round, one measurement of the command's memory and disk use is in [`results/resources.md`](../results/resources.md).

No continuation benchmark results exist under `results/`.

### Shop evaluation · What review caught

| Check | Regressions caught | Tests used |
| --- | ---: | --- |
| ProofMemory review | **3/6** | Saved receipt tests that passed on the base |
| Protected CI | **5/6** | Base test suite against branch code |
| Branch tests | **2/6** | Branch’s own suite against branch code |

Review caught two regressions after the branch weakened its tests. **Review caught nothing protected CI missed.** Both suites caught the missing message in case O2, which review missed. Three safe changes and three completion probes were scored separately. [Protocol](../evaluation/README.md) · [All 12 cases](../evaluation/results.md)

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

“Not found in code read” describes the scope of the inspection. Other versions, integrations and plugins may differ. Compare ProofMemory’s [admission](../internal/gate/gate.go) and [recall](../internal/memory/memory.go) paths.

## Limits

- **Partial proofs pass the gate:** `PM-573ada7cc5c867e5` claimed `{ error: { code, message } }` but never checked `error.message` (`results/transfer/proof-upgrade.json`). It was [replaced](../results/publish/2027-01-02.json).
- **Pre-existing suite failures:** `alreadyFailing` excludes failing base suite files from blocking (`internal/gate/gate.go`).
- **Test isolation:** Node 25 and later block networking under `--permission`. Older Node uses `unshare -r -n` on Linux when the probe succeeds or `sandbox-exec` when available on macOS. Networking stays open on Windows below Node 25 and when no fallback is available. `--test-isolation=none` shares one process per call. Fake TAP output can spoof admission, and regex test-edit checks can be bypassed (`internal/run/tests.go`, `internal/gate/changes.go`).
- **Ledger, signatures & revocation:** Plain `audit` checks no signatures, cannot detect truncation of whole trailing records or a rebuilt chain, and `checkChain` tolerates an incomplete trailing `{` line (`internal/store/store.go`). `audit --signatures --pub FILE` verifies unencrypted Ed25519 receipt-hash signatures only and share event hashes (not `superseded`, `revoked`, `confirmedBy`, `successor` or `note` events), trusts `--pub`, still misses trailing receipts removed with their signatures. Set `PROOFMEMORY_PUB` in the process environment to a trusted raw Ed25519 public key file to require a valid signature after chain validation for recall, review, strict review, counter, doctor checks and handoff. Missing or invalid signatures leave a proof unchecked, and an unsigned share does not count; run `sign ID` again after sharing. Revocations count unsigned. Replay signing is opt-in and submit is unaffected. `export` and `dashboard` check the hash chain only (`export` omits `signatures.json`). `revoke` is local only.
- **Scope:** Replay requires dependency-free `node:test` tests. The `submit` dependency warning (`internal/gate/dependencies.go`) is advisory only, skips unreadable or unparseable JSON, and checks `package.json` dependency sections (including `npm:` aliases) against 12 hardcoded names at edit distance 1, missing other names, distance ≥ 2, homoglyphs, `bundledDependencies`, `overrides`/`resolutions`, lockfiles and transitive dependencies. `map` misses dynamic imports, computed paths, aliases, and non-JS/TS files. `brief.jsonl` and `stats.jsonl` stay local to one clone; `brief check` checks file scope only.
- **Unverified paths:** The continuation benchmark has no results under `results/`. OAuth callers see raw Meko text before filtering.
- **CI:** `.github/workflows/test.yml` runs the showcase tests, `proofmemory-demo gate`, the ledger audit, `gofmt`, `go vet`, and Go tests on Ubuntu, Windows, and macOS, plus `proofmemory review` built from the base commit on pull requests (Ubuntu).

## License

Apache License 2.0 ([`LICENSE`](../LICENSE)). Reused files from FlakeLedger are listed in [`NOTICE`](../NOTICE).
