# ProofMemory

The goal: Claude Code and Codex share one Meko memory, and only decisions proven by a test run are allowed into it.

**Status: Phase 0.** Checking that both agents can share a memory through Meko. The proof gate, CLI and MCP server are not built yet.

Entry for ContextCon (HackerEarth x YugabyteDB), Challenge 1: "One Memory, Every Coding Agent".

## Agent connection settings

The Meko address is in `.mcp.json` (Claude Code) and `.codex/config.toml` (Codex). Both are set up for OAuth sign-in and contain no keys:

1. Start `claude` and `codex` once in this folder, and approve or trust the project when asked.
2. Run `claude mcp login meko` and `codex mcp login meko`.

This sign-in has not been confirmed to work yet.

## Licence

Apache-2.0. See `LICENSE`.
