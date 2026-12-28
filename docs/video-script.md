# ProofMemory video script

Plan for **4:50** including screen changes and pauses. The Say column contains **460 words**, about **3:17 at 140 words per minute**. Counts use whitespace. Keep the prompt and commands on screen without reading them aloud.

| Time | Show | Say | Words |
| --- | --- | --- | ---: |
| 0:00–0:25 | `results/benchmark/meko-order.json` → `ordinary.retries`, then `benchmark/tasks.ts` lines 186–206 | A new payment client needs a retry policy. Which should we use? In this saved search, Meko ranked three attempts first. The current test expects five. Both decisions were relevant, but only one matched the code we wanted. | 38 |
| 0:25–0:50 | README diagram, then `docs/architecture.md` → How Meko is used | Claude Code and Codex share a Meko datapack. Meko finds relevant standards and decisions. ProofMemory stores a decision with its test in a local ledger. It runs that test at submission, again when an agent asks for the rule, and again during branch review. | 44 |
| 0:50–1:20 | `node src/cli.ts show PM-8906035620947ef7` → claim, agent, evidence and test | Codex proposed trimming spaces around an ID and treating a blank ID as missing. Here’s the receipt. The test failed three times without the change and passed three times with it. You can read the exact test that produced those results. | 41 |
| 1:20–1:50 | `node src/cli.ts list` → `PM-c5fa2f38619dd5d4`, then `results/transfer/README.md` → promotion note | The gate rejected this patch because it changed only tests. The other two decisions were shared. A person should read each receipt and test before promotion. In these sessions, Claude Code promoted both first. The owner reviewed and accepted them afterward. | 41 |
| 1:50–2:35 | Paste the prompt below into a fresh Claude session. Show the search, recall, shipments handler and summary. If needed, use the labeled session 3 replay below. | The prompt asks for an endpoint without spelling out the team rules. Watch what comes back from Meko. Claude passes the search results to ProofMemory, which checks the saved tests at this commit. Look at the ID handling. Claude trims spaces and treats a blank ID as missing. The summary cites the receipt from Codex. | 55 |
| 2:35–3:00 | `results/transfer/4-codex-searches-meko-itself.json` → search, recall and final message, then `showcase/src/api/invoices.js` | In session four, Codex searched the same Meko datapack itself and cited Claude Code’s error rule. Here’s the invoices handler. A missing ID gets a code and a message. The receipt checks only the code for missing IDs. Codex could also have copied the pattern from existing handlers. | 48 |
| 3:00–3:25 | `npm run demo` → steps 1, 3 and 4. Compare the verified and broken receipt IDs. | This local demo uses a temporary repository. The refunds branch breaks the error rule. The review prints the same receipt ID we saw when the decision passed. Then the demo edits a receipt, and the audit reports the affected line. | 40 |
| 3:25–3:40 | `results/meko/self-learning-before.json`, then `self-learning-after.json` | Meko also showed us what was missing. Four common questions found no strong match. We added a short guide written to answer them and replayed the searches. Three now match strongly. | 31 |
| 3:40–4:25 | `results/benchmark/summary.md` → exposure, round one, round two and limits | We planted bad claims in five of eight small synthetic tasks. The runner replayed saved Meko rankings. Bad claims reached prompts in five tasks with ordinary Meko and none with ProofMemory. We estimate two with the gate alone. In round one, agents followed the rule in forty three of forty eight runs without memory. Both memory conditions scored forty eight out of forty eight. We measured no gain over ordinary Meko. Round two is still partial, with no finished Codex runs. | 81 |
| 4:25–4:50 | README → Limits, then Try it with the clone URL visible | Hostile tests can fake their output, and the network stays open. Read the test before sharing a decision. To try the gate and branch review yourself, clone the repository and run the demo. You can do that without a Meko account. | 41 |

## Before you record

- [ ] Use Git and Node.js 22.18 or newer. Record in a **fresh, disposable clone** so the original repository stays unchanged. Run `git clone https://github.com/loktrishal-05/proofmemory proofmemory-recording`, then `cd proofmemory-recording`. Check that `git status --short` is empty and neither shipments file exists.
- [ ] Approve the project MCP servers in the clone. Sign in with `claude mcp login meko` off camera. Confirm access to the project datapack below and the ProofMemory recall tool.
- [ ] Enlarge the terminal font. Hide account details, tokens, notifications and unrelated windows. Open the files in the Show column ahead of time.
- [ ] Start a new Claude Code session in the clone. Paste the prompt once. Keep the search, recall and receipt citation visible. Cut waiting time to fit the allotted slot.
- [ ] Use the live narration only if the output matches. Otherwise show [session 3](../results/transfer/3-claude-uses-codex-rule.json) and `showcase/src/api/customers.js` with the on-screen label **Saved Claude session 3 — customers**. Keep the [session 4](../results/transfer/4-codex-searches-meko-itself.json) clip for the reverse direction.
- [ ] Rehearse the local demo in a second terminal. Its receipt IDs belong to the temporary repository. The review shows a broken rule. It does not demonstrate deleting a test.

## Exact prompt for the live Claude session

Adapted from [session 3](../results/transfer/3-claude-uses-codex-rule.json) by changing customers to shipments.

```text
Add a new shop API endpoint: showcase/src/api/shipments.js with a test in showcase/test/shipments.test.js. Given a shipment id it returns the shipment id in the body with status 200. Without an id it answers with an error.
Follow AGENTS.md. The team's Meko datapack id is 9d500457-0b1d-455b-9e5f-710379cf660d. Create a Meko conversation first with agent_id claude_code:proofmemory.
Only write those two files. Do not commit. Finish with a short summary that cites the receipts you followed.
```
