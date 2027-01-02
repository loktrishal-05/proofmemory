# Video script

Under five minutes. Record at the repository root with a large terminal font. Run each command once before recording. Never show `.env`, keys or account pages.

Before recording: `go install ./cmd/proofmemory ./cmd/proofmemory-demo`, and open Claude Code and Codex signed in to Meko.

| Time | On screen | Say |
| --- | --- | --- |
| 0:00–0:20 | Title slide, then the problem slide | "This is ProofMemory. Claude Code and Codex share team decisions through Meko. Shared memory keeps old rules: in this saved Meko search, the replaced rule, three retries, ranked above the current one, five. So every rule carries a test, and the test runs again before an agent gets the rule." |
| 0:20–0:45 | Diagram slide | "An agent proposes a rule with a test. The gate admits it only if the test fails without the change and passes with it. A person publishes it. The next agent searches Meko, and ProofMemory reruns the test at its commit." |
| 0:45–1:25 | `proofmemory-demo gate` | "Here is the gate on a temporary repository. This rule is admitted: its test failed before the change and passes after. This proposal only edits tests, so there is nothing to prove, and it is rejected." |
| 1:25–2:30 | **Live, in Codex:** "I am about to add a payouts endpoint to the shop API in showcase/. Recall the team rules first, with receipt IDs." Show the Meko search, the recall answer and the cited IDs | "Now a fresh Codex session. It searches Meko, ProofMemory reruns the matching tests, and only rules that pass come back. Codex gets two rules with their receipt IDs. One was proved by Claude Code, the other by Codex." |
| 2:30–2:55 | Meko web page for the datapack: memories, knowledge base, decision trace, artifact | "Meko holds the shared memories, the project guide, a decision trace and the review report. After we added a guide written for four questions, Meko's self-check moved from zero to three high matches on them." |
| 2:55–3:35 | `proofmemory counter PM-4f3ded38e823f97f --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch`, then `results/publish/2027-01-02.json` | "A proof can be weak, and you can check. Our first error rule never looked at the message, so removing it went unnoticed. We wrote a stronger proof and published it; Meko confirmed it, and recall now withholds the old one. Both removals are caught." |
| 3:35–4:20 | Round 4 results slide | "We ran four small tasks where a proven rule had been replaced. With ProofMemory, agents followed the current rule in 24 of 24 runs, with ordinary Meko in 15, with no memory in 20. Repeated on the final code: 24, 14 and 22. Nine misses with Meko: three wrote the old rule, six wrote no file. Two tasks showed no difference. In round one, with Git history, we found no gain over ordinary Meko." |
| 4:20–4:45 | Limits slide, then repository link | "The gate trusts the test report, there is no operating system sandbox, and it covers node tests only. ProofMemory does not replace CI. It carries a rule and its proof to the next agent." |

Notes:

- The live section is the one thing that shows Meko working. If a call fails, record it again; never show a saved answer as live.
- Record in a fresh clone. A rehearsal on 2 January returned both rules (`results/plugin/codex.json`).
- The rehearsal ran before the error rule was replaced; a live run now cites `PM-4f3ded38e823f97f`.
