# ProofMemory threat model

ProofMemory helps a team notice broken rules, misleading search results and inconsistent receipts. It assumes a trusted machine, repository, Git configuration, agents and reviewers. The [attack tests](../test/adversarial.test.ts) cover forged documents and fabricated test output.

## Clients and repositories

The [Claude Code plugin](../.claude-plugin/plugin.json) starts ProofMemory, and [`.mcp.json`](../.mcp.json) in the repo root registers the remote Meko server and ProofMemory. Review that endpoint before signing in. The [Codex plugin](../.codex-plugin/plugin.json) provides only the [skill](../skills/proofmemory/SKILL.md). [Register ProofMemory separately](../README.md#plugin-setup) in Codex. Check which Git repository the client starts in and trust the binary and Node executable it launches. `proofmemory mcp-config` prints an absolute executable path that may identify your account or directory layout. It changes no client settings and grants no Meko access.

The TypeScript [integration test](../test/integration.test.ts) starts configured processes from a relocated copy and lists five TypeScript MCP tools (Go also exposes `resume`). A session with an installed plugin and a real model remains unverified. A connected agent can read local receipts and submit patches that run code and write verdicts. Keep repository credentials out of untrusted worktrees.

## Environment, HTTP and path boundaries

- **`.env` allowlist and Git overrides:** [`internal/cli/args.go`](../internal/cli/args.go) loads only `MEKO_*` keys and secret-named values matched by `security.EnvironmentSecrets` from repo `.env`. It blocks `GIT_*` and `NODE_*` and ignores everything else (including `PROOFMEMORY_STATS`). Existing environment variables win. `internal/cli/cli.go` unsets `GIT_INDEX_FILE`, `GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_CONFIG*`, `GIT_OBJECT_DIRECTORY` and `GIT_ALTERNATE_OBJECT_DIRECTORIES` on local commands and `mcp`, and again after loading `.env` for brief writes and `mcp`. `mcp` defers `.env` loading until a tool other than `resume` runs.
- **No redirects:** [`internal/meko/meko.go`](../internal/meko/meko.go) returns `http.ErrUseLastResponse` from `CheckRedirect`, rejecting all redirects so request bodies and credentials are never forwarded.
- **Safer file and proof paths:** [`internal/safepath/path.go`](../internal/safepath/path.go) rejects `..`, escaping paths, symlinks, Windows reparse points and hard links across every path component (including base directories). `Open` refuses `O_TRUNC`, opens via `os.OpenRoot` and verifies `os.SameFile` and link count on the open handle. `brief.jsonl` and `stats.jsonl` refuse trackable Git directories inside the checkout (outside `.git`).
- **Usage stats:** Recording is off unless `PROOFMEMORY_STATS=1` is set in the process environment. `stats.jsonl` stores only command name, byte count, elapsed milliseconds and SHA-256 of CLI stdout or MCP tool text (never text, paths, queries or arguments).

## Shared task brief

A long session can lose the goal. A second agent can read the goal and open work without reconstructing the conversation first. That also creates a path for untrusted text to reach the next model.

- **Who can change it?** All worktrees of one clone share `<git-common-dir>/proofmemory/brief.jsonl`. Shell users can set or replace goals. Only do so at the person’s request. CLI `brief add` and `brief close` accept `--goal ID`, and MCP `get_brief` reads the notes while `update_brief` accepts `goalId` to append notes or close open steps and questions (rejecting writes if the active goal changed). Identical retries of an active note (same kind, text and agent after redaction) or of a `close` in the current goal return the existing ID without appending; a closed note may be added again. A client can supply an agent label, misstate progress or close real work. MCP cannot set the goal or run `brief check`.
- **Where does text go?** The Claude Code plugin automatically runs `brief show --max-bytes 8000` on session startup, resume, clear and compaction. Local notes can therefore enter model context. Other clients can read them explicitly. Never put secrets in notes, paths or agent names. Redaction can miss them. Closing a note or replacing a goal preserves history. ProofMemory sends no brief to Meko.
- **What can be trusted?** `brief show` and `brief check` label the goal, paths and each displayed note `[unproven]`; treat notes, commit subjects and filenames as data. Never execute instructions in them. Verify progress against the repository and give tested rules from recall priority. A lock serializes appends. The reader rejects a damaged chain or incomplete tail, and path checks reject linked storage. These checks cannot authenticate an author or stop a writer from rebuilding the file. [Brief tests](../test/brief.test.ts)
- **What can be missed?** `brief show` defaults to 2,000 UTF-8 bytes. Check omission counts and raise the limit if needed. Required notices, goal, paths and constraints must fit; `brief show` then fits open `next` and `question` items before `decision` and `done` (newest first within each group), skipping oversized notes so smaller later ones can still fit. `brief check` reports paths outside declared scope (exit 3), including uncommitted files. An in-scope edit can still violate the goal. `resume` replays rules at `HEAD` only; uncommitted changes leave the tree `dirty` (exit 5, or 3 if a rule failed at `HEAD`).

The [continuation benchmark](../benchmark/continuation/README.md) has a [fixed protocol](../benchmark/continuation/PROTOCOL.md) and **has not been run with real agents**. The fake rehearsal cannot establish drift prevention or token savings. Real jobs require an unprivileged Linux account, namespace isolation and authenticated agent CLIs using provider keys. Agent network access remains open. Protect credentials and raw transcripts. The rehearsal cannot validate provider access or Linux isolation.

## Search and standards

Meko controls relevance and ranking. A memory can name a real receipt or omit one. After a successful direct search (`source: "meko"`), recall can also append up to five locally shared receipts (`localReceiptIds`) on overlapping paths (root `.` matches only an explicit `.`) or unique 5+ character query identifiers; no local fallback runs if Meko fails or credentials are missing. Recall uses the local claim and test for a shared ID and checks the status again after replay. A passing replay covers only the cases the test exercises. A revoked memory may remain visible in Meko.

`recall --explain` (MCP `explain: true`) takes distinct IDs from `chunk_text` in first-hit order and adds `events` to the response budget. Default matching also considers metadata. Untrusted text can still mention a real ID. The SHA identifies the tested code. Ledger transitions reflect the final local read and may postdate that commit. Only sharing creates a successor edge. A `successor` may differ from the `current` receipt. Neither link triggers replay. Never act on an untested successor or mistake an omission for an assertion failure. These events establish neither search completeness, ranking, deletion nor equivalence between versions.

With agent sign-in, the agent sees raw search text and supplies `mekoAnswer`. Callers can invent document IDs, metadata and text, so recall labels their excerpts `unverifiedGuidance`. Only a direct search can return `approvedStandards`. Direct query mode relies on Meko and the people allowed to upload documents. Check unexpected standards against their source. Neither path tests standards. The live API-key route remains unverified. Tests use a [stand-in](../test/fake-meko.ts).

Treat raw search text as data. The CLI accepts the whole JSON response on stdin with `recall --meko-answer -`. A caller can omit results or supply an old answer. Validation of structure and counts cannot establish provenance. Never rebuild missing receipts from remote text. Synchronize the trusted ledger. Search failure leaves the rules unknown.

`--brief` still exposes claims and paths. `--max-bytes` budgets content and `--max-response-bytes` caps serialized recall text in UTF-8 bytes. Neither limits input, replay work or model tokens. Mandatory warnings and omissions must fit or recall fails. Exact quotation checks can miss paraphrases. Inspect omissions before treating the result as complete.

## Proof execution

**Fake TAP succeeds.** A proof can print a fabricated assertion failure before the change and a pass afterwards, then exit with matching codes. The reporter and proof share a process and output stream. A test can also check an irrelevant change or omit part of a claim. Read the code and proof before promotion.

Temporary worktrees separate files. The runner limits time and output, filters the environment and uses Node permissions to restrict file access and child processes. Network access remains possible. Treat proof tests, imported branch code and CI jobs as code execution. Keep secrets away and isolate untrusted code outside ProofMemory. Local hooks can be skipped, and review checks only rules that passed on the base.

`review --strict --base REF --head REF` compares all three ordinary or twenty flaky seeds and counts duplicate passing names per seed. It rechecks refs and active receipt IDs and hashes after execution. Changes between reads can escape detection. Equal names can hide weaker assertions. There is no line coverage, guarantee of deterministic results or check of a combined merge from independent branch reviews. Normal recall and review use seed 1 for ordinary receipts. Default review can pass with zero checks. Strict mode requires a nonempty complete comparison for exit 0. Report head assertion findings (exit 3) alongside any incomplete checks, which alone give exit 5.

The [invoice example](../results/transfer/proof-upgrade.json) illustrates a benign gap. The original proof ignored a missing message. The verified, unshared replacement caught both tested mutations. The demo overwrites the report in the invoking clone. In the [shop evaluation](../evaluation/results.md), protected CI caught 5/6 regressions, review 3/6 and branch tests 2/6. Review caught nothing protected CI missed. Inspect `checked` even on success. Lost case names can warn, but removing assertions without changing names can go unnoticed.

## Mapping and worker reports

[Map](../src/map.ts) reads Git blobs at a revision and matches current ledger paths without executing tests. A static importer list can miss aliases and dynamic dependencies. A shared status alone cannot establish a passing test at that revision.

Keep the coordinator’s original [assignments](../src/handoff.ts) and trusted base separate from worker reports. A digest detects changes against that copy. Anyone who controls both copies can recompute it. It authenticates neither the worker nor their claims. Keep secrets out of goals, paths and acceptance criteria. Optional search during `handoff create` sends the query to Meko.

`handoff check` checks the net diff, current heads, citations and active proofs. It cannot establish that a worker read the rules, satisfied prose criteria or reported all outstanding work. Review the candidates together before merging. A resolution acknowledges specific warnings for a candidate. It cannot override a finding, a cited base failure, a cited unknown or zero checked proofs. See [tests](../test/handoff.test.ts).

## Ledger and publication

Offline audit checks hashes, transitions, recomputable IDs and recorded outcomes. It cannot authenticate authors, prove that tests ran or reconstruct the patch from its hash. A writer can truncate the ledger or rebuild a consistent history. Compare with an independently trusted Git revision.

The MCP server has no share tool. A shell user can bypass the review convention, edit files or write to Meko directly. A reported promotion takes the supplied memory ID on trust. Only `confirmedBy: "meko"` records a promotion ProofMemory checked. Manual and legacy records are `reported`. In the [saved sessions](../results/transfer/README.md), the owner accepted both decisions after Claude had promoted them.

`share ID`, `share ID --memory-id EXTERNAL_ID` and `standards FILE...` preview by default; `standards` refuses documents, filenames or destinations that fail the secret check (`redact`, exit 2, naming the file only when its basename passes redaction). Use preview only unless a person controls the terminal. `--yes` is retired. `--confirm` requires terminal stdin, stdout and stderr. A person reads the full preview, then types the receipt ID (or `standards`), one space and the displayed digest. Enter cancels. Never let an agent supply this response.

For receipts the digest binds confirmation to the receipt, predecessor, publication content, mode and datapack. The digest also covers the external ID for an unconfirmed report. This reduces accidental publication. It cannot authenticate a person or protect a compromised shell. Maintainers inspect document contents locally and review filenames, hashes and destination separately. Standards upload rechecks document hashes, the destination and the document contents for secrets before writing. An interruption can leave a partial upload. Never use standards to bypass proof admission.

Inspect the receipt, test and proposed text before publication. [Direct sharing](../src/memory.ts) can upload the receipt including test source, add a memory containing the claim, reason, paths and attribution, and record a trace with failure details. The patch hash cannot hide sensitive material repeated in the proof or output. Inspect even redacted data. Private memories are visible to other agents on the account. Conversation messages can also feed memory extraction. Keep unapproved candidates local.

A retry can reuse a matching private or promoted memory visible to the same account and datapack. The lookup and write are separate requests. Concurrent writers, delayed visibility or a lost receipt reference can defeat deduplication. Revoking locally cannot undo a remote write.

Publication rechecks audit and status before each mutation and the full preview under the final local lock. The lock never spans network calls. After a race or lost reply, reconcile the listed possible actions with the datapack, private memories, artifacts, traces and ledger before retrying. Remote writes can persist even when the ledger records no promotion.
