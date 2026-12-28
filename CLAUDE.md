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
- `node benchmark/run.ts --report` rewrites the benchmark summary, and `node docs/build.ts` rebuilds the demo page and slides. Neither spends usage.
- There is nothing to install. Keep it that way unless the user agrees.

## Meko
- Project datapack: `9d500457-0b1d-455b-9e5f-710379cf660d`. The two benchmark datapacks hold wrong claims on purpose. Never recall from them for real work.
- Claude Code is signed in. Codex is not: its sign-in timed out on 28 Dec 2026.

## Benchmark
- Round 1 is complete: 144 of 144 runs. Round 2 is partial and has no finished Codex runs, so draw no conclusion from it.
- ProofMemory showed no gain in rule-following over ordinary Meko in round 1. Always say so next to the bad-claim result.

## Next step
1. The user reads `PM-573ada7cc5c867e5` and `PM-8906035620947ef7`, which were shared before a person had read them. Revoke any that they do not accept.
2. The user runs `codex mcp login meko` and approves it. Then repeat the Claude to Codex session with Codex searching Meko itself, and save it in `results/transfer`.
3. Optional: put `MEKO_API_KEY` and `MEKO_DATAPACK_ID` in `.env` and run `node src/cli.ts doctor`, to test the API-key path on hosted Meko.
4. The user records the video (`docs/video-script.md`), then decides on making the repository public and publishing `docs/site`.
5. Ask before running the benchmark again: it spends Claude and Codex usage.
