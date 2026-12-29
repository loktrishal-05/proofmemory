# Architecture

## Who decides what in the intended flow

| Question | Decided by | Not decided by |
| --- | --- | --- |
| Is this decision proven? | A test that fails without the change and passes with it | The agent, or any model |
| May the team see it? | A person who read the receipt and test | The agent |
| Which decisions matter for this task? | Meko's search | |
| What does the rule say? | The receipt in the ledger | The text in Meko |
| Is it still true here? | The same test, run again at this commit | The date of the memory |
| Does this branch break it? | The same test, run against the branch | The branch's own tests |

## Life of a decision

```mermaid
stateDiagram-v2
  [*] --> Submitted
  Submitted --> Rejected: the test proves nothing, or the change breaks something
  Submitted --> Inconclusive: the test failed for another reason
  Submitted --> Verified: fails without the change, passes with it
  Verified --> Shared: a person promotes it in Meko
  Shared --> Superseded: a newer receipt for the same rule is shared
  Verified --> Revoked: a person withdraws it
  Shared --> Revoked: a person withdraws it
```

Rejected and inconclusive decisions stay in the ledger with their reason. They are never sent to Meko.

## One feature, from design to merge

```mermaid
sequenceDiagram
  participant X as Codex
  participant P as ProofMemory
  participant H as Person
  participant M as Meko
  participant C as Claude Code
  X->>P: submit_decision (change + test)
  P->>P: run the test without and with the change
  P-->>X: receipt PM-8906035620947ef7
  H->>P: read the receipt and test
  H->>M: add and promote the memory
  C->>M: knowledgebase_search
  M-->>C: memories and approved standards
  C->>P: recall_decisions (Meko's answer)
  P->>P: run the test again at this commit
  P-->>C: rules that still hold
  C->>C: write the code, cite the receipt
  H->>P: review --base main --head branch
  P-->>H: broken receipts, or none
```

In the [saved sessions](../results/transfer), Claude Code promoted the first two shared receipts before the owner read them. The owner reviewed and accepted both on 28 December 2026. The gate rejected another receipt because its patch changed only tests.

## How Meko is used

| Meko feature | Use here |
| --- | --- |
| Datapack | One for the project. Two more hold the benchmark, so planted wrong claims never mix with real rules |
| Knowledge base | Style guide, API rules and an architecture decision record. Recall returns them as approved, not as proven |
| Agent memory | A verified decision is added here first |
| Collective memory | A person promotes the decision, and then every agent can find it |
| Hybrid search | Picks the receipts and standards that match a task |
| Conversations and traces | Each agent session has a conversation. Sharing stores why the decision was accepted |
| Artifacts | The receipt, or a review result |
| Token usage | Recorded per agent session |
| Self-learning | Weak searches showed what the knowledge base lacked. An [agent guide](agent-guide.md) was added and the [searches replayed](../results/meko/self-learning-after.json) |

`memory_search` reads all private memories of one user, whichever agent wrote them. An unproven candidate stored there would leak to the other agent, so candidates never leave the ledger.

## Two ways to reach Meko

With a key, `recall_decisions` filters Meko's answer before the agent sees it. With only a sign-in, the agent reads Meko's raw answer first and recall then says which rules hold. The key path has been tested against a stand-in server, not hosted Meko.

1. **The agent's own sign-in (OAuth).** The agent calls `knowledgebase_search` and passes the answer to `recall_decisions`. No key is stored.
2. **An API key in `.env`.** ProofMemory calls Meko itself for `share ID --yes`, `standards`, `doctor` and `recall --query`. The MCP tool `recall_decisions` also uses the key when given a `query` without a `mekoAnswer`.

Both paths use receipt IDs to look up rules in the ledger. ProofMemory does not verify that standards text passed in by an agent came from Meko.

## Limits

Hostile test code can fake its own test output. A person must read the test before sharing. The hash chain can reveal edits, but removing whole records from the end or rebuilding the chain can go undetected.

## Files

| File | Job |
| --- | --- |
| `src/gate.ts` | Checks a decision and writes the verdict |
| `src/run.ts` | Clean Git checkouts and restricted test runs |
| `src/store.ts` | The hash-chained ledger |
| `src/memory.ts` | Share, recall, review and revoke |
| `src/meko.ts` | The Meko client |
| `src/mcp.ts`, `src/cli.ts` | What agents and people call |
| `benchmark/` | Tasks, repository builder and runner |
| `showcase/` | The small app the agents worked on |
| `results/` | Saved benchmark runs and agent sessions |
| `docs/build.ts` | Builds the demo page and slides from the saved results |
