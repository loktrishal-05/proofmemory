# ProofMemory video script

Plan for **4:50** including screen changes and pauses. The Say column contains **445 words**, about **3:11 at 140 words per minute**. Counts use whitespace. Keep the prompt and commands on screen without reading them aloud.

| Time | Show | Say | Words |
| --- | --- | --- | ---: |
| 0:00–0:18 | `results/benchmark/meko-order.json` → `ordinary.retries`, then `benchmark/tasks.ts` lines 186–206 | How many times should a payment client try? Meko ranked three attempts ahead of five in this saved search. The current test expects five. | 24 |
| 0:18–0:35 | README diagram, then the recall slide in `docs/site/slides.html` | Claude Code and Codex share a Meko datapack. Meko finds relevant decisions. ProofMemory reruns their saved tests at the next agent’s commit and returns the rules that pass. | 28 |
| 0:35–0:55 | `node src/cli.ts show PM-8906035620947ef7` → claim, agent, evidence and test | Codex proposed trimming spaces around IDs and treating blank IDs as missing. Here’s the test. It failed three times without the change and passed three times with it. | 28 |
| 0:55–1:25 | Run the [commit guard commands](#commit-guard). Show the staged diff, finding, receipt ID and clean status. | I’ll install the hook and remove trimming from orders. The test passed on the current commit and failed on my staged edit. There’s the Codex receipt. Git blocked the commit. Developers can skip the hook. I’ll restore the file. | 39 |
| 1:25–1:42 | `node src/cli.ts list` → `PM-c5fa2f38619dd5d4`, then `results/transfer/README.md` → promotion note | The gate rejected a patch that changed only tests. A person should read each receipt before sharing. Claude promoted both decisions before the owner reviewed and accepted them. | 28 |
| 1:42–2:17 | Paste the prompt below into a fresh Claude session. Show search, recall, handler and summary. Alternatively use the labeled session 3 replay. | The prompt leaves out the team rules. With agent sign-in, Claude sees raw Meko results before ProofMemory checks the tests. Claude trims spaces, treats blank IDs as missing and cites the Codex receipt. Existing handlers already do this. | 38 |
| 2:17–2:35 | `results/transfer/4-codex-searches-meko-itself.json`, then `showcase/src/api/invoices.js` | In the other direction, Codex searched the same datapack and cited Claude’s error rule. Invoices return a code and a message for missing IDs. How much does the receipt check? | 30 |
| 2:35–2:56 | `node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch` → `caught`, `survived` and exit 3 | Let’s try two changes against that receipt. Removing the code trips an assertion. Removing the message survives. The test checks that the code is a string. It never checks the message. | 31 |
| 2:56–3:21 | `evaluation/results.md` → O2, W1 and W2, then the shop slide | On this small shop, branch tests caught two of six regressions, protected CI caught five and ProofMemory review caught three. Review caught nothing protected CI missed. Protected CI ran the original suite on branch code. Both suites caught the missing message. | 41 |
| 3:21–3:40 | `results/benchmark/summary.md` → round 1 scores and round 2 limits | The agent benchmark measured rule following. Round one showed no gain over ordinary Meko. Both memory conditions scored forty-eight out of forty-eight. Agents could read Git history. Round two is incomplete. No Codex runs finished. | 35 |
| 3:40–4:11 | Round 3 slide → 108 of 120 finished and matched row (6/24, 18/24, 21/24, 24/24) | Round three used five small synthetic tasks with planted conflicts. The runner put memory text in prompts. We matched each task, agent and repeat only when all four conditions finished. Out of twenty-four matches, agents followed the rule six times without memory, eighteen with ordinary Meko, twenty-one with the gate alone and twenty-four with ProofMemory. | 55 |
| 4:11–4:26 | Stay on the same slide. Highlight the second row (10/30, 18/30, 21/30, 30/30). | After seeing the results, we counted twelve missing target files as failures. Out of thirty each, the scores were ten, eighteen, twenty-one and thirty. | 24 |
| 4:26–4:50 | `test/adversarial.test.ts` → document and TAP tests, then README → Try it offline | Our regression tests show that caller-supplied documents appear only as unverified guidance. A test can still fabricate both passing and failing output. We tested API keys only against a stand-in. ProofMemory’s contribution is carrying a decision and its test to another agent at recall. | 44 |

## Before you record

- [ ] Use Git and Node.js 22.18 or newer. Record in a **fresh, disposable clone**. Check that `git status --short` is empty and neither shipments file exists.
- [ ] For the live clip, omit `MEKO_API_KEY` and the project `.env`. Approve the project MCP servers and sign in to Meko off camera. Confirm access to the project datapack below and the ProofMemory recall tool.
- [ ] Enlarge the terminal font. Hide account details, tokens, notifications and unrelated windows. Open the files in the Show column ahead of time.
- [ ] Start a new Claude Code session in the clone. Paste the prompt once. Keep the search, recall and receipt citation visible. Cut waiting time to fit the allotted slot.
- [ ] Use the live narration only if the output matches. Otherwise show [session 3](../results/transfer/3-claude-uses-codex-rule.json) and `showcase/src/api/customers.js` with the on-screen label **Saved Claude session 3 — customers**. Keep the [session 4](../results/transfer/4-codex-searches-meko-itself.json) clip for the reverse direction.
- [ ] Rehearse both invoice patches. Keep the receipt ID and both outcomes visible. Trim command waits to fit.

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

Start with a clean status. At 0:55, run these lines in that clone. Pause on `findings` and `PM-8906035620947ef7`. Show `--no-verify` as a caption only.

```powershell
node src/cli.ts hook install
$file = 'showcase/src/api/orders.js'
((Get-Content -Raw $file) -replace '(?m)^.*id\.trim\(\).*\n', '') | Set-Content -NoNewline -Encoding ascii $file
git add -- $file
git --no-pager diff --cached -- $file
git commit -m "Demo trimming regression"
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
