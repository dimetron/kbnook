---
type: ADR
title: Offer every tool as a shell command too
description: "The `kbnook` binary is also a command line: each MCP tool has one command that calls the same `notebook.Service` operation."
tags: [adr]
status: stable
generated: { by: claude-code/fable-5.2, at: 2026-12-20T21:26:01Z }
adr_status: accepted
---

# Context

kbnook could only be used through an MCP client. A person who wants to look something up, a script or CI job that records a decision, and an agent that has a shell but should not spend context on ten tool schemas all had to speak the protocol or edit the bundle files by hand, bypassing the index, the log and the version checks.

The domain already lives behind `notebook.Service` with no knowledge of MCP ([ADR 5](/adr/0005-keep-the-mcp-surface-to-ten-tools.md) keeps the handlers thin), so a second caller is cheap. The alternatives were a separate binary, which doubles what is released and installed, and a generic `kbnook call <tool> <json>` that drives the MCP tools in-process, which stays in step by construction but gives people JSON to write and JSON to read.

# Decision

The `kbnook` binary is also a command line: each MCP tool has one command that calls the same `notebook.Service` operation.

- Commands are named `<noun> <verb>` after the tools: `notebook list|create`, `note write|read|edit|list|search|delete`, `adr create|update`. `serve` names the MCP server, and `kbnook` without a command still serves, so existing client configurations keep working.
- They live in `internal/cli`, a sibling of `internal/mcpserver` with the same inward dependency on `internal/notebook`. `cmd/kbnook` only chooses between them.
- Storage settings (`--data`, `--notebook`, `--s3-*`) are the global flags the server already has and go before the command. A command works on the default notebook unless it is given `--notebook`.
- Output is text for people by default. With `--json` it has the field names of the matching tool result, so a script reads the same data from either surface. Long text comes from a flag, a file or standard input (`--body-file -`).
- A command reads a note whole: `offset` and `max_bytes` exist on the tool to protect a model context, and a shell has pipes for that.
- Changes are attributed to `kbnook-cli/<version>` unless `--actor` or `KBNOOK_ACTOR` names someone, for example `human:ada`.
- No dependency is added: the standard `flag` package parses each command.

# Consequences

- Notebooks are usable from a terminal, a script, a CI job or `docker run`, with the same validation, log and index as over MCP.
- There are two surfaces to keep in step. A new or changed tool needs its command and a test for it in the same change; `AGENTS.md` and the `mcp-tool` skill say so.
- Error texts are worded per surface: tool errors name the next tool to call, command errors name the next command.
- On the filesystem store, a version check and the write that follows it are atomic only inside one process. A command that writes a note at the same moment as a running server, or as another command, can overwrite that other change to the same note instead of failing with a conflict. S3 checks the version on the server and is not affected. Point several writers at one directory only when they write different notes, or run one server and let everything else go through it.
- Each command pays for opening the store and, for list, search and backlinks, loading the notebook; nothing is cached between invocations.

Later change: the filesystem caveat above no longer holds. `store.FS` now takes a lock file for every conditional write, so commands and a server sharing a directory cannot overwrite each other, and the end-to-end tests check it.
