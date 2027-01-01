# Cross-agent continuation benchmark

Read [the fixed protocol](PROTOCOL.md) before execution. Run commands at
the repository root with Go 1.27+ (`proofmemory-bench` or `go run ./cmd/proofmemory-bench`),
Git, and Node 22.18 or later (for proof grading). No third-party dependencies.

```sh
proofmemory-bench continuation --dry-run
go test ./...
```

The rehearsal runs all 48 slots in temporary storage. Its stand-in reads the
task, edits the module and invokes the real local brief CLI. It deliberately
gets some answers wrong and supplies no token counts. Its output says
**Fake rehearsal only**. It never invokes either provider or writes real results.

## Real execution

Only the following command spends provider usage. Run it again after an
interruption to fill the unreserved slots.

```sh
proofmemory-bench continuation --execute
```

Use an unprivileged account on Linux with user, mount and PID namespaces
enabled, standard util-linux tools (including unshare with --root and --wd,
mount and setpriv), a merged /usr layout and system CA certificates.
Use a private checkout and temporary storage outside system directories.
Node, Git, Claude Code and Codex must be available inside the allowlisted
system paths in [isolate.sh](isolate.sh), such as /usr/local/bin or /usr/bin.
The CLIs must support the round 3 models and flags. Provide
`ANTHROPIC_API_KEY` and `CODEX_API_KEY` in the process environment. Only the
relevant key is passed to each agent. Home-directory logins are unavailable.
Preflight checks executable availability and filesystem isolation without
invoking either agent. It cannot check model access, quota or valid credentials.

The launcher uses a private filesystem root, process namespace, home and
temporary storage on every invocation. The only writable host directory
mounted inside is the disposable job repo. The root identity inside maps to
the unprivileged caller and capabilities are dropped before execution.
The outer sandbox lets Claude use Bash and Codex write Git-private notes.
Never run the inner agent command by itself. Agent network access remains
available for provider calls. Use a host that does not serve the checkout or
results over the network. Keep the raw files private since transcripts and
stderr can contain sensitive data.

## Results

```sh
proofmemory-bench continuation --report
```

This command needs only Go 1.27+ (or the installed `proofmemory-bench` binary) and the saved data. It regenerates
`results/benchmark/continuation/summary.md` without replaying code or
launching agents. Each directory next to `plan.json` reserves one launch.
It contains the request and starting module, raw process result including
stdout and stderr, and the finalized result with measurements, final module,
brief capture or per-check booleans. Wall time includes namespace startup
and excludes repository preparation, brief capture and grading.

A missing result in a reserved directory means interruption. Keep the
directories even after failures. The runner rejects changed inputs on resume.
The report labels partial data and retains losses. Never combine different
plans or use rehearsal output as evidence.
