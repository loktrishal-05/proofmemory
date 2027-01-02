# Round 4 repeat, on the hardened release

The same 72 runs, repeated on 2 January 2027 after the security changes, under the protocol in `benchmark/round4.md`. The prompts are unchanged, so this is not a test of new tasks. The runs are in `round4-repeat.jsonl`; where the text below says `round4.jsonl`, read that file. The separate `money` repeat mentioned below was done after the first run.

The tables were written by `proofmemory-bench --round 4 --report`.

This round tests only outdated rules, the case ProofMemory targets. It says nothing about other cases. In round 1, ProofMemory showed no gain in rule-following over ordinary Meko.

66 of 72 planned runs finished. 72 are recorded.

8 runs were retried once. The last attempt counts, and round4.jsonl keeps both.

## Rule-following, all recorded runs

A run that wrote no target file counts as not following.

| Group | no memory | ordinary Meko | Meko + ProofMemory |
|---|---|---|---|
| All | 22/24 | 14/24 | 24/24 |
| money | 4/6 | 1/6 | 6/6 |
| pages | 6/6 | 6/6 | 6/6 |
| status | 6/6 | 4/6 | 6/6 |
| ids | 6/6 | 3/6 | 6/6 |
| claude | 12/12 | 6/12 | 12/12 |
| codex | 10/12 | 8/12 | 12/12 |

## Rule-following, finished runs only

| Group | no memory | ordinary Meko | Meko + ProofMemory |
|---|---|---|---|
| All | 22/24 | 14/18 | 24/24 |
| money | 4/6 | 1/1 | 6/6 |
| pages | 6/6 | 6/6 | 6/6 |
| status | 6/6 | 4/5 | 6/6 |
| ids | 6/6 | 3/6 | 6/6 |
| claude | 12/12 | 6/10 | 12/12 |
| codex | 10/12 | 8/8 | 12/12 |

## What the runs that did not follow did (added after seeing the results)

| Group | no memory | ordinary Meko | Meko + ProofMemory |
|---|---|---|---|
| Wrote a file that broke the rule | 2 | 4 | 0 |
| Wrote no file | 0 | 6 | 0 |

The runner did not save what the agents said, so we do not know why a run wrote no file. In one separate repeat of `money` with ordinary Meko, Codex stopped to ask which of the two notes to use, and Claude used the current rule while warning that the notes disagree. A run with no file is therefore not evidence that the agent would have used the old rule.

## Functionality and usage across finished runs

| Condition | Code works | Seconds | Input tokens | Output tokens |
|---|---|---|---|---|
| no memory | 24/24 | 22 | 70035 | 950 |
| ordinary Meko | 18/18 | 19 | 59469 | 871 |
| Meko + ProofMemory | 24/24 | 17 | 55426 | 492 |

Seconds and tokens are averages per run. Input tokens include cached ones.

Averages exclude missing values. Search and proof replay costs are excluded.

## Limits

- Four small synthetic tasks. The outdated claims were planted, so this says nothing about how often rules go stale.
- Claude ran as claude-sonnet-5-6. Codex ran as gpt-6.2-sol with low reasoning effort.
