# ProofMemory video script

Plan for **4:41** including screen changes. The Say column contains **483 words** counted by whitespace, about **3:27 at 140 words per minute**. Record offline clips in advance and cut wait times. Label the brief demo as scripted and the earlier sessions and search results as saved. Leave paths and flags on screen.

| Time | Show | Say | Words |
| --- | --- | --- | ---: |
| 0:00–0:18 | [Opening slide](site/slides.html) → shared task brief | After a long session, an agent can lose track of the goal. A second agent opens the repository. Where did the first stop? Which correction still matters? | 27 |
| 0:18–0:41 | `proofmemory-demo brief` → first and second views | Here’s a scripted handoff. The goal is to verify order lookups without changing the handlers. The first worker records a passing test. The next reads the brief, checks for a missing ID, confirms HTTP four hundred and closes that step. | 40 |
| 0:41–1:05 | [Hook](../.claude-plugin/plugin.json) → `SessionStart` → [shop resume clip](#offline-clips) | Worktrees share these unproven notes. Claude Code reloads them after compaction. Run resume manually to rerun active proof tests offline. Here one saved proof passes at HEAD, and changed paths show the new refunds handler and test. | 37 |
| 1:05–1:28 | [Fixed continuation protocol](../benchmark/continuation/PROTOCOL.md) → label **Not run** | Would the brief help? The continuation benchmark compares the same partial code alone, with the visible conversation, or with the brief. It needs Linux and authenticated Claude Code and Codex CLIs. The real experiment hasn’t run. We have no evidence of token savings or drift prevention. | 46 |
| 1:28–1:49 | `proofmemory show PM-8906035620947ef7` → test and evidence, then `proofmemory list` | Now consider a team decision. Codex proposed trimming shop IDs and treating blanks as missing. Its test failed three times before the patch and passed three times afterwards. A separate patch changing only tests was rejected. | 36 |
| 1:49–2:11 | Publication slide → `share`, manual report, `standards`, `--confirm`. Show no credentials or live confirmation. | Today, a person reviews the full preview and types the receipt ID and digest at a trusted terminal. The old yes flag is retired. Historically, Claude promoted both shop decisions before the owner approved them. Both count as reported. | 39 |
| 2:11–2:30 | [Saved session 3](../results/transfer/3-claude-uses-codex-rule.json) and [session 4](../results/transfer/4-codex-searches-meko-itself.json) → citations | Claude searched Meko and cited the Codex rule for customers. Codex searched the same datapack and cited Claude’s error rule for invoices. Existing handlers showed both patterns. Either agent could have copied them. | 33 |
| 2:30–2:53 | [Saved answer replay](#offline-clips) → `--brief --explain`, `commit`, `rules`, `events` | Here’s a complete saved search answer. ProofMemory reruns the local test at this commit. Explain shows what happened to each relevant hit using today’s ledger. It never follows a replacement automatically. The response limit measures bytes. Token counts can vary. | 40 |
| 2:53–3:13 | `proofmemory review --strict --base HEAD^ --head HEAD` → `totals`, `findings`, `inconclusive` | Ordinary review uses the first seed for a steady proof. Strict review checks every recorded seed. Only base passes run again. Report both assertion findings and incomplete checks, even when they happen together. | 33 |
| 3:13–3:34 | [Invoice patches](#offline-clips) → [case O2](../evaluation/results.md) and regression totals | This receipt promises an error code and message. Removing the message slips through. Protected CI caught five of six regressions, including this one. Review caught three, branch tests two. Review caught nothing protected CI missed. | 35 |
| 3:34–3:57 | [Round 1](../results/benchmark/summary.md) → keep both scores beside prompt exposure | Round one showed no gain in rule following over ordinary Meko. Both scored forty-eight out of forty-eight. Planted bad claims reached prompts on five of eight tasks with ordinary Meko and zero with ProofMemory. Round two was incomplete. | 38 |
| 3:57–4:26 | [Round 3](../results/benchmark/round3-summary.md) → matched sets and missing files | Round three supplied memory in the prompt on five synthetic tasks. Across twenty-four complete sets, agents followed the rule eighteen times with ordinary Meko, twenty-one with admission alone and twenty-four with replay. All three gains over admission came from Claude on retries. Twelve Codex runs produced no file. Neither stale task had complete Codex sets. | 55 |
| 4:26–4:41 | [Agent setup](../README.md#plugin-setup) → limits, then repository URL | The live API key route and installed plugins with real models remain unverified. You can try the brief and replay a saved search offline. | 24 |

## Offline clips

Use PowerShell at the root of a disposable clone with Git, the `proofmemory` binary (or Go 1.27+), and Node.js 22.18 or newer (for `node:test` proofs). Mask local paths and account details. No live Meko or plugin session is needed.

For the resume clip, use `proofmemory` from the `showcase` folder of a disposable checkout at shop revision `da532d1`. Show `[passed] PM-573ada7cc5c867e5` and the two refund paths. This checkout has no active brief.

```powershell
proofmemory resume --since 7965f9b
```

Replay the complete session 1 answer. The caller supplies the JSON and any document excerpts are unverified guidance. The two budgets cover content and full recall JSON respectively.

```powershell
Get-Content -Raw results/transfer/meko-answer-1.json | proofmemory recall --meko-answer - --brief --explain --path showcase/src/api/invoices.js --max-bytes 1200 --max-response-bytes 4096
```

The saved answer predates `document_id` on document excerpts. Expect `ignoredWithoutReceipt: 2` and an empty `unverifiedGuidance` array.

Try each invoice patch independently. Keep `caught`, `survived` and exit 3 visible.

```powershell
proofmemory counter PM-573ada7cc5c867e5 --patch showcase/counterexamples/remove-code.patch --patch showcase/counterexamples/remove-message.patch
```

For the opening demo, show `brief goal`, `brief add`, `brief show` and `brief close` in [the demo source](../cmd/proofmemory-demo/brief.go). Caption `brief check` as a file scope check only. The plugin requests 8,000 bytes on startup, resume, clear and compaction. The CLI and MCP default to 2,000. Use the [protocol](../benchmark/continuation/PROTOCOL.md) for the study slide. Keep fake rehearsal scores off screen.

For publication, show the [preview fields](architecture.md#publication) only. The old `--yes` option is retired. Manual reports also require terminal confirmation. Maintainers type `standards` and the digest for documents. Only `confirmedBy: "meko"` indicates checked promotion.
