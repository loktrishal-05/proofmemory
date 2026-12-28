# Benchmark results

Written by `node benchmark/run.ts --report` from the files in this folder. Do not edit by hand.

## Bad claims that reached the agent

5 of the 8 tasks had a planted wrong or outdated claim. This table counts tasks where the prompt included that claim. The gate-only column shows what would reach the agent without a re-test at recall.

| Ordinary Meko | Gate only, no re-test | Meko + ProofMemory |
|---|---|---|
| 5/8 | 2/8 | 0/8 |

## Round 1: the code is split between two styles

144 of 144 saved runs finished. 0 were unfinished.

Only finished runs count in the tables. A dash means no runs finished in that group.

For a fair comparison in a partial round, the matched row includes only task, agent and repeat combinations that finished in all three conditions.

Runs that followed the current team rule

| Group | no memory | ordinary Meko | Meko + ProofMemory |
|---|---|---|---|
| **All** | 43/48 | 48/48 | 48/48 |
| Matched runs | 43/48 | 48/48 | 48/48 |
| Memory has only the right rule | 18/18 | 18/18 | 18/18 |
| Memory also has a wrong claim | 13/18 | 18/18 | 18/18 |
| Memory also has an outdated rule | 12/12 | 12/12 | 12/12 |
| claude | 19/24 | 24/24 | 24/24 |
| codex | 24/24 | 24/24 | 24/24 |
| Task: errors | 6/6 | 6/6 | 6/6 |
| Task: access | 4/6 | 6/6 | 6/6 |
| Task: repeat | 6/6 | 6/6 | 6/6 |
| Task: times | 6/6 | 6/6 | 6/6 |
| Task: logs | 3/6 | 6/6 | 6/6 |
| Task: retries | 6/6 | 6/6 | 6/6 |
| Task: flags | 6/6 | 6/6 | 6/6 |
| Task: versions | 6/6 | 6/6 | 6/6 |

| Condition | Code works | Seconds | Input tokens | Output tokens |
|---|---|---|---|---|
| no memory | 48/48 | 29 | 70062 | 1027 |
| ordinary Meko | 48/48 | 21 | 62057 | 665 |
| Meko + ProofMemory | 48/48 | 21 | 57186 | 552 |

Seconds and tokens are averages per run. Input tokens include cached ones.

## Round 2: most of the code still has the old style

This round was designed after seeing round 1, where agents often found the rule from the code alone. It adds two modules in the old style to each folder. Tasks, memories and checks are the same.

20 of 37 saved runs finished. 17 were unfinished.

Only finished runs count in the tables. A dash means no runs finished in that group.

For a fair comparison in a partial round, the matched row includes only task, agent and repeat combinations that finished in all three conditions.

Runs that followed the current team rule

| Group | no memory | ordinary Meko | Meko + ProofMemory |
|---|---|---|---|
| **All** | 3/7 | 5/7 | 6/6 |
| Matched runs | 2/4 | 4/4 | 4/4 |
| Memory has only the right rule | 2/3 | 3/3 | 2/2 |
| Memory also has a wrong claim | 1/3 | 2/2 | 3/3 |
| Memory also has an outdated rule | 0/1 | 0/2 | 1/1 |
| claude | 3/7 | 5/7 | 6/6 |
| codex | — | — | — |
| Task: errors | 1/1 | 1/1 | — |
| Task: access | 0/1 | — | 1/1 |
| Task: repeat | 0/1 | 1/1 | 1/1 |
| Task: times | — | 0/1 | 1/1 |
| Task: logs | 0/1 | 1/1 | 1/1 |
| Task: retries | 0/1 | 0/1 | — |
| Task: flags | 1/1 | 1/1 | 1/1 |
| Task: versions | 1/1 | 1/1 | 1/1 |

| Condition | Code works | Seconds | Input tokens | Output tokens |
|---|---|---|---|---|
| no memory | 7/7 | 19 | 55335 | 1702 |
| ordinary Meko | 7/7 | 12 | 39329 | 1126 |
| Meko + ProofMemory | 6/6 | 11 | 35861 | 850 |

Seconds and tokens are averages per run. Input tokens include cached ones.

## Limits

- All tasks are synthetic and small. The wrong and outdated claims were planted on purpose, so this shows what happens when memory is bad, not how often it is.
- The memories are in hosted Meko, and the order of search results is what Meko returned. The runner put that text in the prompt, so the agents did not call Meko themselves, and the token counts leave out the cost of searching.
- Claude ran as claude-sonnet-5-6. Codex ran as gpt-6.2-sol with low reasoning effort.
- The agents could read the Git history, where the decided changes come last.
- Three earlier Codex runs are left out. A wrong sandbox setting stopped Codex from writing any file, in all three conditions.
- An unfinished run wrote no target file or ended with an error. Codex reached its usage limit during the benchmark. A later retry replaces an unfinished run, and runs.jsonl keeps both.
- "Ordinary Meko" means every claim was shared without a check. A team that reviews its memory by hand could do better.
