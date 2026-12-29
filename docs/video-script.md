# ProofMemory video script

Plan for **4:50** including screen changes and pauses. The Say column contains **448 words**, about **3:12 at 140 words per minute**. Counts use whitespace. Keep the prompt and commands on screen without reading them aloud.

| Time | Show | Say | Words |
| --- | --- | --- | ---: |
| 0:00–0:18 | `results/benchmark/meko-order.json` → `ordinary.retries`, then `benchmark/tasks.ts` lines 186–206 | How often should a payment client retry? Meko ranked three attempts first in this saved search. The current test expects five. Both rules matched the question. | 26 |
| 0:18–0:35 | README diagram, then `docs/architecture.md` → How Meko is used | Claude Code and Codex share a Meko datapack. Meko finds decisions and standards. ProofMemory keeps each proven decision with its test and reruns it at recall and review. | 28 |
| 0:35–0:55 | `node src/cli.ts show PM-8906035620947ef7` → claim, agent, evidence and test | Codex proposed trimming spaces around IDs and treating blank IDs as missing. Here’s the test. It failed three times without the change and passed three times with it. | 28 |
| 0:55–1:30 | Run the [commit guard commands](#commit-guard). Show the staged diff, blocked commit, receipt ID and clean status. | I’ll install the hook and remove trimming from orders. Here’s the staged change. Git runs the check before committing. The test passed on the current commit and failed on my edit. There’s the same receipt from Codex. Git blocked the commit. This flag lets developers skip the hook. I’ll restore the file. | 52 |
| 1:30–1:50 | `node src/cli.ts list` → `PM-c5fa2f38619dd5d4`, then `results/transfer/README.md` → promotion note | The gate rejected a patch that changed only tests. A person should read each receipt and test before sharing. Claude Code promoted both rules first. The owner reviewed and accepted them later. | 32 |
| 1:50–2:30 | Paste the prompt below into a fresh Claude session. Show search, recall, shipments handler and summary. If needed, use the labeled session 3 replay. | The prompt leaves out the team rules. Without a key, Claude sees the raw Meko results before ProofMemory checks the saved tests. Claude trims spaces, treats blank IDs as missing and cites the Codex receipt. Existing handlers already do this. | 40 |
| 2:30–2:55 | `results/transfer/4-codex-searches-meko-itself.json` → search, recall and final message, then `showcase/src/api/invoices.js` | In session four, Codex searched the same datapack and cited Claude Code’s error rule. Invoices return a code and message for missing IDs. The receipt checks only the code for missing IDs. Codex could have copied existing handlers. | 38 |
| 2:55–3:15 | `npm run demo` → steps 1, 3 and 4. Compare the verified and broken receipt IDs. | In this temporary repository, the refunds branch breaks the error rule. Review names the original receipt. Then the demo edits a receipt and the audit flags the affected line. | 29 |
| 3:15–3:30 | `results/meko/self-learning-before.json`, then `self-learning-after.json` | Four questions had no strong match. We wrote a guide for those questions and ran them again. Three matched strongly. This tells us little about other searches. | 27 |
| 3:30–3:45 | `results/benchmark/summary.md` → round 1 scores and round 2 limits | Round one showed no gain over ordinary Meko. Both memory conditions scored forty-eight out of forty-eight. Agents could read Git history. Round two is incomplete. No Codex runs finished. | 29 |
| 3:45–4:16 | `docs/site/slides.html` → Round 3. Keep the full slide visible, including 108 of 120 finished and the round 1 comparison. Highlight the matched row (6/24, 18/24, 21/24, 24/24). | Round three tested the gate alone on five small synthetic tasks with planted conflicts. The runner put memory text in the prompt. The protocol matched each task, agent and repeat only when all four conditions finished. Out of twenty-four matches, agents followed the rule six times without memory, eighteen with ordinary Meko, twenty-one with the gate alone and twenty-four with ProofMemory. | 61 |
| 4:16–4:30 | Stay on the same slide. Highlight the row added after seeing the results (10/30, 18/30, 21/30, 30/30). | After seeing the results, we scored all recorded runs, counting twelve missing files as failures. Out of thirty each, the scores were ten, eighteen, twenty-one and thirty. | 27 |
| 4:30–4:50 | README → Limits, then Try it with the clone URL visible | Hostile tests can fake output, and the network stays open. Read the test before sharing. You can try the gate and branch review in the local demo without a Meko account. | 31 |

## Before you record

- [ ] Use Git and Node.js 22.18 or newer. Record in a **fresh, disposable clone** so the original repository stays unchanged. Run `git clone https://github.com/loktrishal-05/proofmemory proofmemory-recording`, then `cd proofmemory-recording`. Check that `git status --short` is empty and neither shipments file exists.
- [ ] For the live clip, use a session without `MEKO_API_KEY` or a project `.env`. Approve the project MCP servers in the clone. Sign in with `claude mcp login meko` off camera. Confirm access to the project datapack below and the ProofMemory recall tool. The API key path filters memories before the agent sees them. We tested it only against a stand-in server.
- [ ] Enlarge the terminal font. Hide account details, tokens, notifications and unrelated windows. Open the files in the Show column ahead of time.
- [ ] Start a new Claude Code session in the clone. Paste the prompt once. Keep the search, recall and receipt citation visible. Cut waiting time to fit the allotted slot.
- [ ] Use the live narration only if the output matches. Otherwise show [session 3](../results/transfer/3-claude-uses-codex-rule.json) and `showcase/src/api/customers.js` with the on-screen label **Saved Claude session 3 — customers**. Keep the [session 4](../results/transfer/4-codex-searches-meko-itself.json) clip for the reverse direction.
- [ ] Rehearse the local demo in a second terminal. Its receipt IDs belong to the temporary repository. The review shows a broken rule. It does not demonstrate deleting a test.

## Commit guard

Before filming, open PowerShell at the repository root. Make a separate disposable clone for this clip. Keep the hook and Git identity local to that clone.

```powershell
$guard = Join-Path ([IO.Path]::GetTempPath()) ("proofmemory-guard-" + [guid]::NewGuid())
git clone --local --no-hardlinks -c core.hooksPath=.git/hooks . "$guard"
if ($LASTEXITCODE -ne 0) { throw "Clone failed" }
Set-Location -LiteralPath $guard -ErrorAction Stop
git config --local user.name Demo
git config --local user.email demo@example.invalid
$before = git rev-parse HEAD
git status --short
```

Start with a clean status. At 0:55, run these lines in that clone. Pause on `findings` and `PM-8906035620947ef7`. Show `git commit --no-verify` as a caption only.

```powershell
node src/cli.ts hook install
$file = 'showcase/src/api/orders.js'
((Get-Content -Raw $file) -replace '(?m)^.*id\.trim\(\).*\n', '') | Set-Content -NoNewline -Encoding ascii $file
git add -- $file
git --no-pager diff --cached -- $file
git commit
```

After the hook blocks the commit, restore both the index and the working file. The last two commands should show `True` and an empty status.

```powershell
git restore --source=HEAD --staged --worktree -- $file
(git rev-parse HEAD) -eq $before
git status --short
```

## Exact prompt for the live Claude session

Adapted from [session 3](../results/transfer/3-claude-uses-codex-rule.json) by changing customers to shipments.

```text
Add a new shop API endpoint: showcase/src/api/shipments.js with a test in showcase/test/shipments.test.js. Given a shipment id it returns the shipment id in the body with status 200. Without an id it answers with an error.
Follow AGENTS.md. The team's Meko datapack id is 9d500457-0b1d-455b-9e5f-710379cf660d. Create a Meko conversation first with agent_id claude_code:proofmemory.
Only write those two files. Do not commit. Finish with a short summary that cites the receipts you followed.
```
