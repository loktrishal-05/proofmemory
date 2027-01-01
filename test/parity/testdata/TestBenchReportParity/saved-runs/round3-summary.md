# Round 3 benchmark results

**Round 3 is incomplete.** 109 of 120 planned runs finished. 11 are unfinished (11 saved unfinished, 0 not yet recorded).

A run finishes when the agent exits successfully and writes the target file. Only the last attempt for each key counts.

## Exposure to the task’s own planted claim

Each cell shows whether the prompt includes that claim. Ordinary Meko uses all ordinary hits in saved order. Gate only uses all gated hits, including stale rules. ProofMemory replays the gated proofs and keeps only current rules. Unrelated hits stay in order throughout.

| Task | no memory | ordinary Meko | gate only | Meko + ProofMemory |
|---|---|---|---|---|
| access | no | yes | no | no |
| times (stale rule) | no | yes | yes | no |
| logs | no | yes | no | no |
| retries (stale rule) | no | yes | yes | no |
| flags | no | yes | no | no |

## Primary measure of rule-following in matched runs

Fractions count passes of the hidden convention check. A match requires all four conditions to finish for the same task, agent and repeat. A dash means no eligible runs.

| Group | no memory | ordinary Meko | gate only | Meko + ProofMemory |
|---|---|---|---|---|
| Matched runs | 6/24 | 18/24 | 21/24 | 24/24 |
| access | 0/6 | 6/6 | 6/6 | 6/6 |
| times (stale rule) | 0/3 | 0/3 | 3/3 | 3/3 |
| logs | 0/6 | 6/6 | 6/6 | 6/6 |
| retries (stale rule) | 0/3 | 0/3 | 0/3 | 3/3 |
| flags | 6/6 | 6/6 | 6/6 | 6/6 |
| claude | 3/15 | 9/15 | 12/15 | 15/15 |
| codex | 3/9 | 9/9 | 9/9 | 9/9 |
| Wrong claim | 6/18 | 18/18 | 18/18 | 18/18 |
| Stale rule | 0/6 | 0/6 | 3/6 | 6/6 |

For each match, ProofMemory wins if only it follows the rule, loses if only the other condition follows it, and ties if both pass or both fail.

| Meko + ProofMemory vs | Wins | Ties | Losses |
|---|---|---|---|
| no memory | 18 | 6 | 0 |
| ordinary Meko | 6 | 18 | 0 |
| gate only | 3 | 21 | 0 |

## Rule-following without matching

| Group | no memory | ordinary Meko | gate only | Meko + ProofMemory |
|---|---|---|---|---|
| All finished runs | 10/30 | 18/24 | 22/25 | 30/30 |
| access | 0/6 | 6/6 | 6/6 | 6/6 |
| times (stale rule) | 1/6 | 0/3 | 3/3 | 6/6 |
| logs | 0/6 | 6/6 | 6/6 | 6/6 |
| retries (stale rule) | 3/6 | 0/3 | 1/4 | 6/6 |
| flags | 6/6 | 6/6 | 6/6 | 6/6 |
| claude | 3/15 | 9/15 | 12/15 | 15/15 |
| codex | 7/15 | 9/9 | 10/10 | 15/15 |
| Wrong claim | 6/18 | 18/18 | 18/18 | 18/18 |
| Stale rule | 4/12 | 0/6 | 4/7 | 12/12 |
| Unmatched runs only | 4/6 | — | 1/1 | 6/6 |

## Functionality and usage across all finished runs

| Condition | Code works | Seconds | Input tokens | Output tokens |
|---|---|---|---|---|
| no memory | 30/30 | 21 | 65981 | 880 |
| ordinary Meko | 24/24 | 17 | 50844 | 756 |
| gate only | 25/25 | 16 | 49611 | 640 |
| Meko + ProofMemory | 30/30 | 17 | 52343 | 471 |

Seconds and tokens are averages per run. Input tokens include cached ones.

Averages exclude missing values. Search and proof replay costs are excluded.

## Limits and context

- In round 1, ProofMemory showed no gain in rule-following over ordinary Meko. Both scored 48/48.
- All five tasks are small and synthetic. The conflicts were planted, so the results cannot tell us how common bad memory is.
- Each fresh clone has one initial commit and one example of each convention. The separate proof repository is removed after recall, before cloning. Task wording and file names may still favor one example, especially the checkout area in flags.
- The protocol uses three repeats in shuffled job order with Claude (claude-sonnet-5-6) and Codex (gpt-6.2-sol, low reasoning effort).

## No target file and rule-following (added after seeing the results)

The runner put memory text in the prompt for the memory conditions. It recorded whether the target file existed, but did not save what the agent said.

| No target file | no memory | ordinary Meko | gate only | Meko + ProofMemory |
|---|---|---|---|---|
| Both agents | 0 | 6 | 5 | 0 |
| claude | 0 | 0 | 0 | 0 |
| codex | 0 | 6 | 5 | 0 |

These fractions include every recorded run, using the last attempt per key. A missing target file counts as a failure to follow the rule. For files written, we use the hidden convention check.

| Followed the rule | no memory | ordinary Meko | gate only | Meko + ProofMemory |
|---|---|---|---|---|
| All recorded runs | 10/30 | 18/30 | 22/30 | 30/30 |
| claude | 3/15 | 9/15 | 12/15 | 15/15 |
| codex | 7/15 | 9/15 | 10/15 | 15/15 |

In one separate repeat of `retries` with ordinary Meko, Codex stopped to ask which of two conflicting notes to use. We do not know why the recorded runs without a target file stopped.
