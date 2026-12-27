# ProofMemory

Read `BRIEF.md` first. It is a local file, ignored by git.

**Goal:** Claude Code and Codex share one Meko memory, and only decisions proven by a test run are shared.

**Deadline:** 17 Jan 2027, 11:00 PM IST (ContextCon). Freeze features on 10 Jan.

## Rules
- `loktrishal-05/flakeledger`, its backup `Desktop/FlakeLedger-backup.zip` and `Solar-Da` are read-only. Never edit, commit, branch, tag, push, install into or open a PR on them.
- Never print, log or commit keys, tokens or passwords. The user types them.
- Never delete or overwrite existing work.
- Ask before installing software, publishing, making the repo public, or spending money or credits.
- Write readable code, one statement per line. Give complete files.
- Make no claim that a saved result does not support.
- Open sign-ins in Chrome. Say which account to use and what access is requested, then wait.
- Keep this project separate from the other two hackathon projects.
- Read the live Meko docs and tool schemas before coding against them. Never fake Meko with a local fallback.
- Both agents sign in to Meko with OAuth. No API key goes in the agent config.

## Next step
Phase 0: confirm a datapack exists, then show that a memory added by one agent can be read by the other. If datapack creation fails (https://github.com/yugabyte/meko/issues/590), stop and tell the user.
