---
type: ADR
title: Serve two skills as resources and make the index on read
description: "The server carries the skills `kbnook` and `ontology-pipeline` and makes the index from the notes each time it is read."
tags: [adr]
status: draft
generated: { by: "agent:claude-code", at: 2027-01-01T14:59:44Z }
adr_status: proposed
---

# Context

Two things had to be done by hand. An agent that connects to kbnook knew the tools but not how to use them well, unless someone had installed our skills beside it. And the index was wrong after notes were copied, pulled or edited without kbnook, until someone ran `notebook check --fix`.

[ADR 10](/adr/0010-shape-the-surface-for-2026-clients-and-add-a-search-index.md), item 1.4, waits with a skill until Claude Code supports the MCP Skills extension.

# Decision

The server carries the skills `kbnook` and `ontology-pipeline` and makes the index from the notes each time it is read.

- **Skills are plain resources**, `skill://kbnook/SKILL.md` and `skill://ontology-pipeline/SKILL.md`, embedded in the binary and named in the server's instructions. This replaces the wait in ADR 10. The extension's own methods are not built: plain resources need no support beyond what notes already use, and the address is the one the extension would use.
- **One text of each skill.** The files are in `internal/mcpserver/skills/`; `.agents/skills/` links to them.
- **The index is never out of date for a reader.** A read does not write: `index.md` on disk is still updated by the next change that affects it, or by `notebook check --fix`, and `notebook check` still reports a difference.

# Consequences

- No new tool, flag or dependency.
- Reading the index loads the notebook, as a search does. The notes are then in memory for the searches that follow.
- A client whose model cannot read resources does not see the skills. The rules that matter most stay in the instructions.
- `ontology-pipeline` uses two shell commands, `notebook check` and `notebook eval`. It says what to do without a shell, which is more work.
- On Windows a checkout needs symbolic links enabled for `.agents/skills`; the binary does not.
