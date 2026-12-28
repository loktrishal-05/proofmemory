# Video script (under 5 minutes)

Record the terminal at a large font size.
The live Claude session needs a Meko sign-in and access to the project datapack.

| Time | Show | Say |
| --- | --- | --- |
| 0:00-0:30 | `results/benchmark/meko-order.json`, the `retries` line | "Two agents share one memory. We asked Meko for the retry rule. The outdated answer came first, because a memory store cannot know which claim is still true." |
| 0:30-1:00 | The diagram in the README | "ProofMemory stores a claim together with the test that proved it. The same test runs when a rule enters, when it is recalled and when a branch is reviewed." |
| 1:00-1:50 | `node src/cli.ts show PM-8906035620947ef7` | "Codex proposed this rule. Its test failed three times without the change and passed three times with it. A person should read the receipt and test before sharing. Claude Code promoted our first two shared receipts before the owner read them." |
| 1:50-2:20 | `node src/cli.ts list`, the rejected line | "The gate rejected this receipt because the patch changed only tests. There was no code change to prove." |
| 2:20-3:10 | A new `claude` session, asked for a new endpoint | "A fresh Claude session searches Meko, gets the rule that Codex proved, tests it again here, and cites the receipt." |
| 3:10-3:50 | `npm run demo`, the review and tamper parts | "The review names the receipt this branch breaks. Deleting the test does not help. The audit catches this edit, but it can miss a whole record removed from the end." |
| 3:50-4:30 | `results/benchmark/summary.md`, exposure and round 1 tables | "Across 8 tasks, bad claims reached agents in 5 with ordinary Meko, 2 with the gate alone and none with ProofMemory. In round 1, 144 of 144 runs finished. Without memory, agents followed the rule in 43 of 48 runs. Only Claude missed. Ordinary Meko and ProofMemory both scored 48 of 48. We measured no gain in rule-following over ordinary Meko. Round 2 is partial. No Codex runs finished." |
| 4:30-4:50 | The limits in the README, then the repository link | "Hostile tests can fake their own output. Read the test before sharing. ProofMemory also cannot verify that standards an agent passes in came from Meko." |

Before recording, close windows that show your email address, tokens or other projects.
