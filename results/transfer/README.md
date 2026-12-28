# Saved agent sessions

Recorded on 28 December 2026 (IST). Each session was new and headless. Paths and account ids are replaced with placeholders.

| File | What happened |
| --- | --- |
| `1-codex-uses-claude-rule.json` | Codex wrote the refunds endpoint and cited `PM-573ada7cc5c867e5`, which was submitted as `claude_code` |
| `2-codex-submits-two-decisions.json` | Codex proved `PM-8906035620947ef7`. Its claim `PM-c5fa2f38619dd5d4` was rejected |
| `3-claude-uses-codex-rule.json` | Claude searched hosted Meko itself, wrote the customers endpoint and cited both receipts |
| `4-codex-searches-meko-itself.json` | Codex searched hosted Meko itself, wrote the invoices endpoint and cited both receipts |
| `review-of-invoices.json` | `review` re-tested both rules on the invoices branch of pull request 3 and found nothing broken. GitHub's check printed this at 07:14 UTC on 28 December, and the merge followed at 07:15 |
| `review-of-bad-branch.json` | `review` blocked a branch that broke both rules |
| `meko-answer-1.json` | The Meko answer that Codex received in session 1, without the scores |

## What these files do not show

- Codex was not signed in to Meko in session 1, so it received a saved answer from a search that Claude Code ran. It was signed in for session 4, where it could only open a conversation and search.
- Claude Code promoted both decisions in Meko on the owner's general instruction. The owner had not read the receipts first, as the normal flow requires. The two `shared` ledger records say `confirmedBy: "person"`, which is wrong. The ledger is append-only, so they stay, and newer records say `reported`. The owner reviewed and accepted both on 28 December 2026.
- The test of `PM-573ada7cc5c867e5` checks `error.code` when the id is missing. It does not check `message` or other errors.
- The rejected claim was requested on purpose, to test the gate.
- The existing endpoints already followed the rules, so an agent could also have copied them. The benchmark compares runs with and without memory.
- Three tries are not included: one Codex session that stopped because its tool calls had no approval, and two one-file checks of the Codex sandbox.
