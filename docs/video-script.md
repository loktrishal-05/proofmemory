# Video script (under 5 minutes)

Record the terminal at a large font size. Every command below works in a fresh clone, except the two agent sessions, which need your sign-ins.

| Time | Show | Say |
| --- | --- | --- |
| 0:00-0:30 | `results/benchmark/meko-order.json`, the `retries` line | "Two agents share one memory. We asked Meko for the retry rule. The outdated answer came first, because a memory store cannot know which claim is still true." |
| 0:30-1:00 | The diagram in the README | "ProofMemory stores a claim together with the test that proved it. The same test runs when a rule enters, when it is recalled and when a branch is reviewed." |
| 1:00-1:50 | `node src/cli.ts show PM-8906035620947ef7` | "Codex proposed this rule. Its test failed three times without the change and passed three times with it. That is the receipt." |
| 1:50-2:20 | `node src/cli.ts list`, the rejected line | "Codex also submitted a claim that proves nothing. It was rejected, so it never reached Meko or the other agent." |
| 2:20-3:10 | A new `claude` session, asked for a new endpoint | "A fresh Claude session searches Meko, gets the rule that Codex proved, tests it again here, and cites the receipt." |
| 3:10-3:50 | `npm run demo`, the review and tamper parts | "This branch breaks the rule. The review names the receipt it breaks. Deleting the test does not help, and an edited receipt is detected." |
| 3:50-4:30 | `results/benchmark/summary.md` | Read the numbers from the file, including where memory made no difference. |
| 4:30-4:50 | The limits in the README, then the repository link | "A receipt proves only what its test checks. That is why a person reads it before it is shared. ProofMemory: shared memory you can re-run." |

Before recording, close windows that show your email address, tokens or other projects.
