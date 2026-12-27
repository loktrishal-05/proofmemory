# ProofMemory

Claude Code and Codex share one Meko memory, and only decisions proven by a test run are allowed into it.

**Status: Phase 0.** Checking that both agents can share a memory through Meko. The proof gate, CLI and MCP server are not built yet.

Entry for ContextCon (HackerEarth x YugabyteDB), Challenge 1: "One Memory, Every Coding Agent".

## Connect the agents to Meko

1. Create an API key in Meko Cloud.
2. Set it as the `MEKO_API_KEY` environment variable, then open a new terminal.
3. Start `claude` or `codex` in this folder and approve or trust the project when asked.

The connection settings are in `.mcp.json` (Claude Code) and `.codex/config.toml` (Codex). They name the variable and never contain the key.

## Licence

Apache-2.0. See `LICENSE`.
