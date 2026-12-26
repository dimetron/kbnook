---
type: Reference
title: "Beads (bd): Dolt-backed dependency graph of issues as agent task memory"
description: "A Go CLI that gives coding agents a version-controlled SQL issue graph (plus a small keyed `bd remember` store), so its memory is structured work items with blockers and history rather than free-form notes in files."
tags: [agent-memory, cli, dolt, go, graph, research]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Canonical repo: https://github.com/gastownhall/beads. `steveyegge/beads` answers with a 301 redirect to it (checked with the GitHub API), and the Go module path in go.mod is still `github.com/steveyegge/beads`, so both names appear in code and badges. Licence MIT. Language Go. About 29,900 stars. Latest release v1.4.2 (2026-12-21); last push 2026-12-25 (checked 2026-12-26). Maintainer: the gastownhall organisation (project started by Steve Yegge; the README does not name individuals).
- Docs: the README links https://beads.gascity.com/. I could not fetch it or gastownhall.github.io/beads (the sandbox blocked both hosts), so every claim below comes from the repo's own `docs/` folder, README and code.
- What it is: `bd`, a CLI that stores issues ("beads") in Dolt, with hash IDs, typed dependencies and a `bd ready` query that lists work with no open blockers. The README calls it "persistent, structured memory for coding agents" to replace markdown plans. It is task memory first; knowledge memory is a small side feature.

# Memory model
- Unit: an issue (id like `bd-a1b2`, hierarchical `bd-a3f8.1.1`), with title, description, `issue_type`, `status`, `priority`, labels, comments, assignee, due/defer dates, metadata. Types include task, bug, feature, epic and message (threaded, ephemeral).
- Relations (docs/core-concepts/dependencies.md, graph-links.md): typed edges. Blocking: `blocks`, `parent-child`, `conditional-blocks`, `waits-for`. Non-blocking: `related`, `tracks`, `discovered-from`, `caused-by`, `validates`, `supersedes`, plus `relates-to`, `duplicates`, `replies-to`. Blocking edges drive `bd ready`.
- Second plane, "persistent memories" (`memoryops/`): a keyed string store. `bd remember "insight" [--key k]` stores under config key `kv.memory.<key>`; the key is derived from the content if not given. `bd recall`, `bd forget`, `bd memories` read and delete. Package doc says the plane is meant for "tens of" memories, has no paging, and the package is marked EXPERIMENTAL. An opt-in `memories.budget-chars` caps the total size.
- Ephemeral work items: "wisps", removed by `bd purge`.
- Provenance: the audit trail is Dolt history (`bd history <id> --events`).

# Write path
- Agents write explicitly through CLI commands (`bd create`, `bd update --claim`, `bd close`, `bd dep add`, `bd remember`). `bd init`/`bd setup claude|codex|cursor|...` installs instructions (AGENTS.md) and hooks; `bd prime` prints workflow context plus all stored memories and is run at session start by those hooks.
- No LLM extraction on write. Compaction is the one LLM step: `bd admin compact` summarises old closed issues ("memory decay"); modes are agent-supplied summary (`--apply`, no API key) or automatic (needs an Anthropic or MiniMax key). A separate `bd compact` flattens Dolt history.
- Dedup/forgetting: hash IDs prevent collisions; `duplicates` and `supersedes` links mark replaced issues (`bd supersede old --with new`); `bd rules audit/compact` merges near-duplicate Claude rule files.

# Storage and retrieval
- Dolt (version-controlled MySQL-compatible database). Two modes: embedded in-process Dolt in `.beads/embeddeddolt/` (default, single writer), or an external `dolt sql-server` for several writers. `go.mod` also lists `mattn/go-sqlite3`, so the build uses CGO; I did not trace which path uses it. An experimental HTTP backend (`bd serve`, `bd connect <url>`) arrived in 1.4.0.
- Sync: `bd dolt push/pull` against `refs/dolt/data` on the git remote; cell-level merge. `.beads/issues.jsonl` is an export, not the source of truth. Memories auto-resolve merge conflicts (`kv.memory.` prefix, "theirs").
- Retrieval: structured queries, not ranking. `bd ready`, `bd blocked`, `bd list` filters, `bd search` text search (docs/cli-reference/search.md; I did not check its ranking). No vectors or embeddings found.
- Also GitHub, Azure DevOps sync (`bd github sync`, `ado`).

# MCP and other interfaces
- Primary interface is the CLI with `--json`. MCP is a separate Python package, `beads-mcp` on PyPI (`integrations/beads-mcp`, stdio, `command: beads-mcp`). Tools found in `server.py`: `context`, `ready_work`, `list_issues`, `show_issue`, `create_issue`, `claim_issue`, `update_issue`, `close_issue`, `reopen_issue`, `add_dependency`, `comment`, `comments`, `note`, `stats`, `blocked`, `admin`, `discover_tools`, `get_tool_info`. It wraps the `bd` binary; I did not verify that it exposes remember/recall.
- Other: npm package `@beads/bd`, Homebrew, `bd setup` integrations, a Go library (`beads.go`), HTTP backend.

# Isolation, sharing and review
- Per project (`.beads/` in the repo); `--stealth` keeps it out of the main repo; `--contributor` routes planning issues to a separate repo. Multi-agent sharing through Dolt remotes, federation and routing docs (`docs/multi-agent/`), atomic `--claim` (assignee + in_progress) prevents two agents taking one task.
- Versioning is built in: every change is a Dolt commit, with branch/diff/merge. Auth is whatever the git or Dolt remote uses. No review queue for writes beyond Dolt history and PR-style branching.

# Compared with kbnook
It has, kbnook lacks:
- Typed dependency edges with semantics (blocks, waits-for, supersedes), a "ready" query over them, and atomic claim.
- Full version history, branching and cell-level merge between machines (Dolt); sync to remotes and GitHub.
- Ephemeral items, defer/due dates, session-start injection (`bd prime`) wired by `bd setup` hooks.
- LLM-assisted compaction of old items.

kbnook has, it lacks:
- Free-form markdown knowledge notes (beads' memory plane is short keyed strings, "tens of").
- Ranked full-text search (BM25F, citations, backlink boost); beads has filters and a basic search.
- No database and no CGO; single static binary; S3 or directory store; native MCP server in Go on the official SDK (beads' MCP is a Python wrapper over the CLI).
- ADRs, server-maintained index and log, per-notebook isolation by default.

# Ideas for kbnook
1. A `blocked_by`/`supersedes`-style convention inside ADR notes already exists (supersession). Do not generalise to typed edges: it contradicts ADR 7.
2. Session-start priming: beads' `bd prime` injects the memories at session start through hooks. kbnook already carries a capture policy in server instructions; an optional `kbnook prime` CLI command that prints the notebook index plus notes tagged `pinned` would work for harnesses with hooks. Cost: small CLI addition, no new MCP tool (ADR 5), no LLM.
3. A corpus size budget with a warning at 80% (`memories.budget-chars`): a cheap guard against notebook bloat that fits `internal/notebook` as a soft limit reported in `index.md`. Cost: small.
4. Task tracking: out of scope; use beads or similar beside kbnook.

# Sources
- https://github.com/gastownhall/beads (README.md, go.mod, memoryops/doc.go, memoryops/memories.go)
- docs/core-concepts/dependencies.md, graph-links.md, issues.md; docs/cli-reference/remember.md, compact.md, admin docs; integrations/beads-mcp/README.md and src/beads_mcp/server.py (all in the repo)
- https://api.github.com/repos/gastownhall/beads, /repos/steveyegge/beads (redirect), /releases/latest
