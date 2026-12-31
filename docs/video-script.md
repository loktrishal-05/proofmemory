# ProofMemory video script

Plan for **4:40** including screen changes. The Say column contains **450 words** counted by whitespace, about **3:13 at 140 words per minute**. Leave commands and paths on screen. Record offline clips ahead of time and cut waiting time. Label historical sessions and search results as saved.

| Time | Show | Say | Words |
| --- | --- | --- | ---: |
| 0:00–0:17 | `results/benchmark/meko-order.json` → `ordinary.retries`, then `benchmark/tasks.ts` | Should a payment client try three times or five? In this saved Meko search, three ranked first. The current test expects five. | 22 |
| 0:17–0:37 | `node src/cli.ts show PM-8906035620947ef7` → test and evidence | Codex proposed trimming shop IDs and treating blank ones as missing. The test failed three times without the change and passed three times with it. ProofMemory saved the test in this receipt. | 32 |
| 0:37–0:57 | `node src/cli.ts list` → rejected and shared receipts | The gate rejected a proposal that changed only tests. A person should inspect each receipt before sharing. Here, Claude promoted both decisions before the owner read and accepted them. Both promotions are marked reported. | 34 |
| 0:57–1:17 | [Session 3](../results/transfer/3-claude-uses-codex-rule.json) and [session 4](../results/transfer/4-codex-searches-meko-itself.json) → citations | Claude searched hosted Meko and cited the Codex rule for customers. Codex searched the same datapack and cited Claude’s error rule for invoices. Existing handlers showed both patterns, so either agent could have copied them. | 35 |
| 1:17–1:39 | [Saved answer replay](#offline-clips) → `source`, `commit`, `rules` | With agent sign-in, the agent sees raw search results. Here I’m passing a whole saved answer to ProofMemory. It reruns the shared test at this commit. Brief mode keeps the claim and paths. The limit counts bytes. Token counts vary. | 40 |
| 1:39–1:55 | `node src/cli.ts map showcase/src/api/invoices.js --ref HEAD` → tests and statuses | The map finds a direct invoice test and lists receipt statuses without running tests. It misses the shared proofs that load handlers dynamically. | 23 |
| 1:55–2:13 | `node demo/handoff.ts` → assignments in `demo/handoff.ts`, then `checks` | Two scripted workers each get one assignment. The checker compares citations, paths and commits, then reviews each candidate independently. A person still needs to judge the written criteria. | 28 |
| 2:13–2:35 | [Invoice counterexamples](#offline-clips) and `results/transfer/proof-upgrade.json` → `caught` counts | The original receipt promises an error code and a message. Removing the code trips its assertion. Removing the message slips through. In a temporary shop, a stronger test caught both changes. That replacement stayed verified and unshared. | 37 |
| 2:35–2:54 | `evaluation/results.md` → O2 and the six regressions | Protected CI ran the original suite against branch code and caught five of six regressions. ProofMemory review caught three and branch tests caught two. Review caught nothing protected CI missed. | 30 |
| 2:54–3:18 | `results/benchmark/summary.md` → scores alongside exposure | Did filtering change what agents wrote? Round one showed no gain over ordinary Meko. Both scored forty-eight out of forty-eight. Bad claims reached prompts on five of eight tasks with ordinary Meko and zero with ProofMemory. Round two was incomplete. | 40 |
| 3:18–3:49 | [Round 3 slide](site/slides.html) → matched runs | Round three used five small synthetic tasks with planted conflicts. The runner supplied memory in the prompt. We matched each task, agent and repeat only when all four conditions finished. In twenty-four sets, agents followed the rule six times without memory, eighteen with ordinary Meko, twenty-one with admission alone and twenty-four with replay. | 53 |
| 3:49–4:10 | `results/benchmark/round3-summary.md` → stale tasks and missing files | All three gains over admission alone came from Claude on retries. Twelve Codex runs produced no target file. We don’t know why. Codex had no complete sets on either stale task. | 31 |
| 4:10–4:40 | `node src/cli.ts mcp-config` with local paths masked, then `test/integration.test.ts` and the offline demo slide | Claude loads ProofMemory and Meko, which requires sign-in. Codex installs the skill only. Register ProofMemory separately. Both clients exposed all three tools to a fake local model. Real-model sessions with installed plugins remain unverified. The direct API key route was tested only against a stand-in. | 45 |

## Offline clips

Use PowerShell at the root of a disposable clone with Git and Node.js 22.18 or newer. Mask local paths and account details. No live Meko or plugin session is needed.

Replay the complete session 1 answer. The caller supplies the JSON and any document excerpts are unverified guidance. The two budgets cover content and full recall JSON respectively.

```powershell
Get-Content -Raw results/transfer/meko-answer-1.json | node src/cli.ts recall --meko-answer - --brief --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096
```

Try each invoice patch independently. Keep `caught`, `survived` and exit 3 visible.

```powershell
node src/cli.ts counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

Record `node demo/proof-upgrade.ts` in the disposable clone. It rewrites [the report](../results/transfer/proof-upgrade.json) there. Show the original passing on the broken base, then the replacement failing on that base and passing after repair. The new receipt exists only in the temporary shop.
