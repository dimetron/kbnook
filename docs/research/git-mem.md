---
type: Reference
title: "git-mem: git-backed key/value memory MCP server with a cache and Go \"code mode\""
description: "git-mem stores each memory as one JSON file in a git repository (every write a commit) with substring search, git-remote sync with conflict return, and a sandboxed Go interpreter tool, where kbnook stores markdown notes in a versioned blob store with ranked search and no git."
tags: [agent-memory, code-mode, git, go, key-value, mcp, research]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Repo: github.com/imran31415/git-mem (pkg.go.dev: github.com/imran31415/git-mem). MIT, Go, 3 stars, no GitHub release found (install by `go install`), last push 2026-06-14 (19b05ac); maintainer Imran Hassanali. Repo description is empty. Early-stage, small project; a video and an external benchmark repo are linked from the README.
- A stdio MCP server where an agent `get`s and `set`s memories; storage is a go-git repository, so history, blame and merges come from git. Two direct dependencies only: `go-git` (pure Go, no git binary) and `yaegi` (Go interpreter for code mode). MCP, cache, store glue and web UI use the standard library.
- Benchmarks (git-mem vs engram vs the MCP reference memory server, in the separate `git-mem-bench` repo) are **self-reported** by the author; I did not open that repo or run them.

# Memory model
- Unit: a **memory** = one JSON document (`pkg/memory/types.go`): `key` (dotted, e.g. `user.preferences.editor`), `value` (opaque `json.RawMessage`: string, object or array, no schema), `tags[]`, `metadata` (free string map), `updated_at`, `revision` (git commit hash).
- Keys map to a directory tree: `user.preferences.editor` becomes `memories/user/preferences/editor.json`. A tag such as `secret` can opt an entry out of auto-injection (comment in types.go; I did not trace what does the injecting).
- No relations, links, types, confidence, expiry or provenance fields beyond git author/commit. It is a key-value store with history, not a knowledge structure.

# Write path
- The agent writes explicitly: `memSet` (create or update + commit, returns the revision), `memDelete` (commit the removal). Nothing is extracted by an LLM; no hooks.
- Every write is a real git commit built by an incremental in-memory tree model (writes ~1.2 ms regardless of store size for namespaced keys; README figure, self-reported). Optional `-async-writes` returns after updating the working tree and computing the commit hash, flushing objects in the background every 50 ms and replaying uncommitted writes on startup.
- Dedup: none. Forgetting: only explicit delete; history keeps old values.

# Storage and retrieval
- Source of truth: the git repo (`-repo`, default `~/.git-mem`, `git init` on first run). A read-through **LRU+TTL cache** on `memGet` (default 1024 entries, 5 min) plus a full in-memory index of every memory loaded at startup.
- Retrieval: `memSearch` is a case-insensitive **substring scan** over key + value + tags (git_store.go `Search`), optional `limit`; `memList` by key prefix; `memGet` exact key. No ranking, no BM25, no embeddings. The README notes the index holds all values in RAM.
- `memHistory` returns the git commit log for one key (hash, message, author, timestamp).
- Runtime: single binary, pure Go, no CGO, no database server, no LLM.

# MCP and other interfaces
- Transport: stdio only for MCP (hand-written JSON-RPC 2.0 in `pkg/mcp`, not the official SDK). `-http :8080` starts a separate human web control panel instead of MCP (mutually exclusive with stdio).
- Tools (9): `memGet`, `memSet`, `memDelete`, `memList`, `memSearch`, `memHistory`, `memSync`, `memPush`, and `run`. Names are camelCase, not `noun_verb`. I found no tool annotations, resources or prompts in `pkg/mcp`.
- **Code mode** (`run`): the agent submits one Go program; the yaegi interpreter exposes an injected `gitmem` package with `gitmem.Call(name, args)` and `gitmem.Return(v)`. Imports of `os`, `os/exec`, `syscall`, `net`, `unsafe` are rejected before interpretation; every run has a timeout (default 30 s). Its value is collapsing N round trips into one; the README admits locally it costs more CPU than direct calls.
- Web panel: State (view/edit memories), Interpreter, Audit Trail (repo-wide commits), Activity (recent tool calls across all surfaces); JSON API under `/api/`. No CLI subcommands beyond flags.

# Isolation, sharing and review
- Isolation: one repo per memory store; keys namespaced by convention only (`-subdir` option). No per-agent notion, no auth on stdio.
- Sharing: several agents point at one git remote (`-remote-url`, `GIT_MEM_TOKEN` or SSH). Loop is set, push, sync, resolve, push. `memSync` does fetch plus a **file-level three-way merge**: different keys merge, same-key edits are returned as a conflict `{key, base, local, remote}`; git-mem keeps the local value in a merge commit so the remote value stays in history, and the agent decides and re-sets.
- Review: git history/audit trail and the web panel; no approval gate. Value-level merge inside a JSON object is listed as a possible next step, not implemented.

# Compared with kbnook
It has, kbnook lacks:
- Full commit history per key (`memHistory`) with git authors, and a repo-wide audit trail; kbnook has `log.md` and blob versions but not diffs.
- Structured conflict result with base/local/remote values returned to the agent, and push/pull to a git remote.
- Code mode: batching many operations in one tool call.
- Read-through cache and in-memory index; async write-back option; a web UI for humans.
- Schema-free values (any JSON).

kbnook has, it lacks:
- Ranked search (BM25F), citations, backlinks, link graph, ADRs, index/log maintenance, note status/stale_after.
- Conditional writes on a plain directory or S3 with no git dependency; Streamable HTTP; official MCP SDK; resources; tool annotations; per-agent notebooks; CLI parity.
- Human-editable markdown documents (git-mem stores JSON, one value per file).
- Tested multi-process safety against S3-compatible stores.

# Ideas for kbnook
1. **Per-note history/diff on top of versioned blobs**: expose previous versions of a note (`note_read` with a `version` argument) if the store keeps them. Cost depends on whether blobs retain old versions; touches no ADR if kept as an argument (ADR 5).
2. **Structured conflict payload**: when `note_write` fails with `ErrConflict`, return the current version's content and metadata so the agent can merge without a second read. Cost low; fits the "write errors for the calling model" rule.
3. Code mode: not recommended. It needs an interpreter and a sandbox, adds a security surface and conflicts with the thin-handler layout; kbnook's CLI already gives shell-capable agents batching.
4. A read-only web view of a notebook is a possible later convenience; not in scope of current ADRs.

# Sources
- https://github.com/imran31415/git-mem (README.md, pkg/memory/types.go, pkg/store/git_store.go, pkg/mcp/protocol.go and server.go; shallow clone at 19b05ac)
- https://pkg.go.dev/github.com/imran31415/git-mem (module path as named in the brief)
- https://api.github.com/repos/imran31415/git-mem (stars, licence, push date)
