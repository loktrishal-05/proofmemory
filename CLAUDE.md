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

## Team memory
Follow `AGENTS.md`. It holds the memory rules for every coding agent.

## Checks
- `npm test` runs all tests. `npm run demo` shows the gate on a temporary repository.
- There is nothing to install. Keep it that way unless the user agrees.

## Next step
Phase 0 is still open. On 27 Dec 2026 the OAuth sign-in worked, but Meko answered "No Meko account found" for that sign-in.
1. The user finishes sign-up at https://cloud.mekodata.ai with the same account and creates a datapack. If creation fails (https://github.com/yugabyte/meko/issues/590), stop and tell the user.
2. The user puts `MEKO_API_KEY` and `MEKO_DATAPACK_ID` in `.env`. Run `node src/cli.ts doctor` until it exits 0.
3. Share one receipt from Claude Code and recall it from Codex in a new session. Save the output.
4. Ask before running the benchmark: it spends Claude and Codex usage.
