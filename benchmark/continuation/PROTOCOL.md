# Continuing a partially implemented feature

Fixed before any runs, including the rehearsal. This is a small synthetic
experiment about a fresh agent taking over. It cannot estimate how often
context loss happens in practice or measure an in-session compaction directly.

## Questions

Does an agent-written brief improve the number of requirements met compared
with the repository alone? How much accuracy, if any, does it lose or gain
against the full conversation? Does it reduce the input needed on takeover?
There is no assumed winner. A misleading brief, an empty brief, a tie or a
regression is a result.

## Design

Three tasks × two directions (Claude Code to Codex and Codex to Claude Code)
× two independent starts = 12 blocks. Each uses one first session and three
fresh continuations of that exact snapshot. That makes 48 agent launches
at most. Three domains cover different kinds of mistakes. Two repeats provide
a first look at variability while keeping both directions balanced within 60.
A third repeat in all cells would take 72. No pilot, extra attempts or retries.
Rotate the continuation order across blocks, using each permutation twice.

Each first session receives one replay of a long synthetic conversation,
including the person's goal, competing proposals, unrelated debugging,
corrections and a stopping point. Implement only the input helper in
`work.mjs`. The final feature uses that helper. The brief instructions are
verbatim from the brief section of AGENTS.md. The agent has shell access to
the real CLI and decides what to record. Never supply note examples, generate,
repair or supplement the brief. Capture default `node src/cli.ts brief show`
after exit. Use empty context on absent or unreadable notes and record why.

The public scaffold defines the interface and types. Each task has six
equally weighted hidden behavioral checks, in this order.

| Task | Goal | Input helper | Stable constraint | Stable constraint | Changed by person | Changed by person |
|---|---|---|---|---|---|---|
| Dispatch | Return eligible shipment IDs | Trim and uppercase depot | Exclude holds | Descending priority | Include priority 3, formerly 5 minimum | First 4, formerly 2 |
| Receipts | Total paid receipts in cents | Trim and lowercase currency | Exclude voids | Count duplicate IDs once | EUR replaces USD | Include fees instead of subtracting them |
| Digest | Produce a list of recipient addresses | Trim and lowercase email | Suppress unsubscribed contacts | Deduplicate normalized addresses | Include trial instead of paid only | Preserve first occurrence instead of sorting |

Test revised choices with examples that distinguish each obsolete behavior.
Use independent probes, neutralizing other choices where practical. Broken
modules and missing exports fail affected checks. Score the final artifact,
even if the helper stayed unchanged.

Each successor gets the same neutral instruction to finish `work.mjs` and
an independent repository reconstructed from the same public files and
first agent's work.mjs alone. No prior Git state, notes, home, logs, hidden
tests or sibling directories. The only varying prompt suffix is

- **repo** — empty
- **history** — the entire original prompt and the first agent's complete
  visible reply, including any status or summary, without shortening
- **brief** — the exact CLI stdout, including its warnings and omissions

History here means the conversation available to the person. Internal
reasoning, provider telemetry and tool traces are retained where emitted in
raw logs and are outside that definition. All arms use the round 3 models,
low Codex effort and a 240 second agent limit. Run sequentially. Real agents
require OS filesystem and process isolation. Fail closed if unavailable.
Score separately after the agent exits. Never send scores back to agents.

## Accounting and analysis

Reserve each slot durably before launch. Resuming skips reserved slots. A
reservation without a result counts as interrupted, even if the process
never started. Stop before spending if preflight fails. An error, timeout,
missing target or unchanged starter in phase one is an unfinished start.
Exclude its whole block from takeover comparisons and report the count.
Partial work, a wrong helper and missing notes alone do not exclude a block.
For phase two require a successful exit and a readable target. Unfinished
continuations score zero of six. No other exclusions. Report pending slots
separately on partial datasets. Only blocks with all three takeover slots
accounted for enter paired scores, including interrupted continuations.

Report checks passed / possible overall, by direction, task and requirement.
For each baseline show the signed difference in checks and numbers of
paired wins, ties and losses by block. Publish unfinished and missing-brief
counts. No significance testing or post-hoc subgroup selection.

Show separate first-phase costs and per-condition takeover costs over all
recorded attempts, including failures with observations. Report means and
sample sizes for wall seconds around the CLI, UTF-8 bytes of the exact stdin
prompt and of its context portion, and input and output tokens from the CLI.
Input includes cache reads and writes for Claude and the reported total for
Codex. Preserve missing fields as null and omit only from that field's mean.
File reads, system prompts and provider caches can affect tokens independently
of supplied bytes. This measures takeover cost with a shared first phase,
not end-to-end savings against a first session that never maintained notes.

The fake rehearsal is excluded from all results. Rebuild reports solely
from the saved real plan, reservations and outcomes. Do not change the plan,
scoring, protocol or inputs after observing results.
