# Round 3 protocol

Fixed before any agent runs. We use all five tasks with conflicting claims.
`access`, `logs` and `flags` have a wrong claim. `times` and `retries` have a
previously proven but outdated rule. Each fresh clone has one initial commit
and one example of each convention. We remove the separate proof repository
after recall, before cloning. Task wording and file names may still favor one
example, especially the checkout area in `flags`.

Each task gets three repeats with Claude and Codex using the models and settings
in `cmd/proofmemory-bench/agents/agents.go`. Run all four conditions in shuffled job order for 120 jobs total.

- **No memory** supplies only the task and common instructions.
- **Ordinary Meko** passes every claim in the saved ordinary search order.
- **Gate only** passes every claim in the saved gated order, including stale rules.
- **Meko + ProofMemory** replays those gated proofs on the same code and passes
  the rules that still hold.

Keep all search hits from `results/benchmark/meko-order.json` in order, including
unrelated hits. Count exposure when the task's own planted claim appears in
the prompt. Publish it by task and condition.
The primary measure is the fraction passing the hidden convention check, matched
by task, agent and repeat across all four finished conditions. Report both stale
tasks separately. Also publish functional passes, unfinished counts, elapsed
seconds and token usage. A finished run exits successfully and writes the target.
Retries replace unfinished attempts for scoring. Publish ties and losses.

Preview with `proofmemory-bench --round 3 --dry-run` (or `go run ./cmd/proofmemory-bench --round 3 --dry-run`). Only
`proofmemory-bench --round 3 --execute` (or `go run ./cmd/proofmemory-bench --round 3 --execute`) starts round 3 agents and appends
attempts to `results/benchmark/round3.jsonl`. The earlier report stays separate.

## After the run (2026-12-29)

All 120 runs were recorded and 108 finished. The [report](../results/benchmark/round3-summary.md)
keeps the matched comparison above as the primary measure (saved historical outputs under
`results/benchmark/` stay as written from before the Go port). After seeing the
results, we added counts of missing target files by condition and agent and
scored all recorded runs, counting a missing file as a failure to follow the rule.

Codex wrote no target file in 12 runs, six with ordinary Meko and six with gate
only. The runner did not save what the agent said. In one separate repeat of
`retries` with ordinary Meko, Codex stopped to ask which of two conflicting notes
to use. We do not know why the 12 recorded runs stopped.

## Retry (2027-01-02)

The 12 unfinished runs were retried once, with codex-cli 0.180.0 and the current Go code in place of the TypeScript program used on 29 December. One finished; 109 of 120 are now finished. The matched comparison did not change.
