# Round 4 protocol

Fixed before any agent runs, after seeing rounds 1 to 3. Round 3 showed that
ordinary Meko failed the two outdated-rule tasks and ProofMemory passed them.
This round checks that on four tasks not used before: `money`, `pages`, `status`
and `ids`. It tests only the case ProofMemory targets, so it says nothing about
clean or wrong claims.

In each task a rule was proven, then replaced by another proven rule. A fresh
clone with one initial commit has one module in the current style and one in the
old style. The proof repository is removed before cloning.

- **No memory** supplies only the task and common instructions.
- **Ordinary Meko** passes every claim in the saved search order.
- **Meko + ProofMemory** replays those claims on the same code and passes the
  rules that still hold.

There is no gate-only condition: every claim here passed the gate, so it would
receive the same input as ordinary Meko.

The claims were added to the hosted benchmark datapack used in round 1, because
Meko could not create a new one. The search order is what hosted Meko returned
for each task prompt, saved in
`results/benchmark/meko-order-round4.json`. Each task gets three repeats with
Claude and Codex, using the models in `cmd/proofmemory-bench/agents/agents.go`,
in shuffled order: 72 runs.

The primary measure is the fraction passing the hidden convention check over all
recorded runs, where a missing target file counts as not following. Also report
finished runs only. Unfinished runs may be retried once, and the last attempt
counts. Every result is
published, including ties, losses and unfinished runs.

`proofmemory-bench --round 4 --dry-run` previews the inputs and
`proofmemory-bench --round 4 --execute` runs the agents.

## After the run (2027-01-02)

72 runs were recorded. The 8 unfinished ones were retried once, and 66 of 72
finished. All 6 still unfinished are ordinary Meko on `money`, where no file was
written. The [report](../results/benchmark/round4-summary.md) keeps the primary
measure above. After seeing the results, we added counts of runs that broke the
rule or wrote no file, and repeated the `money` case once outside the results to
read what the agents said.

## Repeat on the hardened release (fixed 2027-01-02, before any run)

The same 72 runs are repeated once on the code after the security changes. The
prompts are the same as the first time, so this checks that the result holds
again. It is not a new test of other tasks. The same models, search order,
measure and single retry apply. The first results stay as they are. The repeat is
saved as `results/benchmark/round4-repeat.jsonl` and
`results/benchmark/round4-repeat-summary.md` and published whatever it shows.
