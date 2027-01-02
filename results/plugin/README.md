# Live sessions with the current build

Two sessions on 2 January 2027: [Claude Code](claude.json) and [Codex](codex.json). Each searched the project datapack through its own Meko sign-in, passed the answer to `recall_decisions`, and got both shared rules with nothing unchecked. Neither edited a file.

The files are summaries of the session logs, without account identifiers or local paths. They show that the path works. They do not show that memory changed any code.

## Marketplace installs

Also on 2 January, both plugins were installed from the local marketplace in a fresh clone, run once each and then removed.

- **Claude Code** (`claude plugin install`, local scope): a session loaded the installed plugin and got both shared rules. That session took the ProofMemory server from the clone's `.mcp.json`. With that file moved away, the plugin's own server connected.
- **Codex** (`codex plugin add`, then `codex mcp add`): with the clone's `.codex` folder moved away, a session read the skill from the installed plugin and got both shared rules.

No session logs are saved for these two runs.
