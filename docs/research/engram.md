---
type: Reference
title: "Engram: Go single-binary persistent memory for coding agents on SQLite + FTS5"
description: "Engram stores agent-saved structured \"observations\" in one SQLite file with FTS5 search, session tracking, lifecycle review dates and agent-judged conflict relations, where kbnook stores mutable markdown notes as blobs with no database."
tags: [agent-memory, cli, fts5, go, mcp, research, sqlite, tui]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Repo requested: github.com/egdev6/engram. Checked 2026-12-26: it is a **fork** (4 stars, last push 2026-09-18) of **github.com/Gentleman-Programming/engram**, which is the real project and the one used for this note (all facts below are from the upstream checkout at commit 1d0a41d, 2026-12-25).
- Upstream: MIT licence, Go, ~8,700 stars, latest release v3.9.0 (2026-12-22), maintainer Alan Buscaglia (Gentleman Programming). Trademark file present (TRADEMARKS.md).
- A single Go binary exposing MCP (stdio), a local HTTP API, a CLI and a Bubble Tea TUI over one SQLite database (`~/.engram/engram.db`, or `ENGRAM_DATA_DIR`). README says 14 agent setup targets (Claude Code, OpenCode, Gemini CLI, Codex, Cursor, Windsurf, Pi, ...). Stars/agent count are the project's own README/GitHub numbers.
- Large surface: the docs describe optional cloud replication (Postgres), git-chunk sync, an Obsidian export (beta), a doctor command. Documentation is very long and detail-heavy; I read DOCS.md and docs/ARCHITECTURE.md, TEAM-USAGE.md and grepped code, not all of it.

# Memory model
- Unit: an **observation** (row in `observations`): `title`, `content` (recommended What/Why/Where/Learned layout), `type`, `scope`, `project`, optional `topic_key`, `tool_name`, `pinned`, `review_after`, `revision_count`, `duplicate_count`, `normalized_hash`, soft-delete `deleted_at`, plus reserved `embedding*` columns (schema only; I found no vector retrieval in docs or the search code I grepped).
- Types the tool description teaches: decision, architecture, bugfix, pattern, config, discovery, learning (docs also mention preference, policy, session_summary).
- Scope: `project` (default), `personal`, `global`. Docs state scope is a search/filter signal, not a privacy boundary and does not filter sync (docs/TEAM-USAGE.md).
- Also stored: **sessions** (start/end, summary with Goal/Instructions/Discoveries/Accomplished/Next Steps/Relevant Files) and **user prompts** (own FTS5 table).
- Lifecycle: type-based review defaults (config/preference 3 months; discovery/pattern/decision 6; architecture/bugfix/policy 12). Overdue memories stay searchable with `state: needs_review`; hard expiry is deferred (docs/ARCHITECTURE.md).
- Relations: `memory_relations` rows hold verdicts between two observations: related, compatible, scoped, conflicts_with, supersedes, not_conflict, with status pending/judged/orphaned/ignored, reason, evidence, confidence. This is a typed relation set, unlike kbnook's untyped links.

# Write path
- The agent decides: "Engram trusts the agent to decide what's worth remembering" (ARCHITECTURE.md). `mem_save` takes structured fields; the server does not call an LLM on the MCP path.
- Hooks/plugins (Claude Code, OpenCode, Pi) inject context at session start and prompt capture; `mem_capture_passive` extracts items under a `## Key Learnings:` heading from text.
- Dedup: exact duplicates inside a rolling window are dropped (hash + project + scope + type + title). With `topic_key`, `mem_save` upserts the latest row for project+scope+topic and bumps `revision_count`. `mem_suggest_topic_key` proposes keys like `architecture/auth-model`.
- Conflict surfacing: after `mem_save`, the server finds lexical candidate observations, stores `pending` relations and returns `candidates[]` with `judgment_required: true`. The calling agent then runs `mem_judge` (or `mem_judge_many`, up to 32). Search results later carry `supersedes:` / `superseded_by:` / `conflicts:` annotation lines.
- An optional offline CLI path (`internal/llm`, only imported by `cmd/engram/conflicts.go` and `internal/store/relations.go`) shells out to the Claude Code or OpenCode CLI to compare observation pairs. So an LLM exists in the codebase but outside the MCP request path.
- Updates: `mem_update` needs `expected_project` (ownership assertion) and supports `find`/`replace`. `mem_consolidate` previews then commits with a fingerprint. Deletes are soft (tombstoned) so sync can propagate them. Secrets are redacted before storage.

# Storage and retrieval
- SQLite via `modernc.org/sqlite` (pure Go, so no CGO), WAL, busy timeout 5000 ms. FTS5 virtual tables `observations_fts` (title, content, tool_name, type, project, topic_key) and `prompts_fts`, kept by triggers.
- Ranking: SQLite `bm25()` with column weights, then a reranking step. Default `match_mode` reserves half the result slots for documents containing every term and fills the rest with any-term relevance; `all` and `any` modes exist. A LIKE fallback handles short terms. Search results include `state` and `review_after`.
- Progressive disclosure (3 layers): `mem_search` returns previews, `mem_timeline` gives neighbours in time, `mem_get_observation` returns full content.
- Runtime needs: nothing external. No embedding model, no DB server (Postgres only for the optional cloud server).

# MCP and other interfaces
- MCP library: `github.com/mark3labs/mcp-go` v0.44.0 (not the official SDK). Transport: stdio. Docs list **27 tools**: mem_search, mem_search_prompts, mem_save, mem_update, mem_review, mem_pin, mem_unpin, mem_suggest_topic_key, mem_delete, mem_save_prompt, mem_context, mem_stats, mem_timeline, mem_get_observation, mem_session_summary, mem_session_finalize, mem_session_start, mem_session_end, mem_capture_passive, mem_merge_projects, mem_current_project, mem_list_projects, mem_doctor, mem_judge, mem_judge_many, mem_compare, mem_consolidate. I confirmed these names by grepping `internal/mcp`.
- Profiles trim the surface: `--tools=core` (six tools), `agent` (23), `all` (27); admin tools (delete, stats, timeline, merge_projects) are excluded from the agent profile. Read tools carry `ReadOnlyHint`.
- Other surfaces: CLI (`engram search`, `sync`, `context`, `doctor`, `conflicts`, `cloud ...`), local HTTP API (sessions, observations, search, timeline, export/import), TUI (`engram tui`), Pi package `gentle-engram`. I did not find MCP resources or prompts.

# Isolation, sharing and review
- Scoped by **project** (resolved from explicit arg, then `ENGRAM_PROJECT`, then cwd/git detection, with detailed guardrails against collisions); `all_projects` is an explicit opt-in for reads. Not per agent: sessions carry the writer but memory is shared per project.
- Sharing: git sync exports gzipped JSONL chunks plus a manifest into `.engram/chunks/` (prompts excluded by default); optional Engram Cloud replication per enrolled project with managed users/tokens. Local mutation sequences and delete tombstones handle convergence.
- Review: `mem_review` lists overdue observations and marks them reviewed; `mem_pin` is local-only. There is no human approval gate on writes. History: `revision_count` and observation versions (a test file mentions versions); I did not verify a full per-edit history API.

# Compared with kbnook
It has, kbnook lacks:
- Typed, agent-judged relations between memories (supersedes/conflicts) surfaced in search results, with pending-candidate detection on save.
- Session lifecycle (start/end/summary/finalize), prompt capture, and hooks/plugins that inject context automatically.
- Topic-key upsert and exact-duplicate suppression; type-based `review_after` defaults.
- Profiles that shrink the tool list (core 6 tools); a TUI; HTTP API; git-chunk sync and cloud replication; secret redaction.
- Soft deletes with tombstones; `all_projects` cross-project search.

kbnook has, it lacks:
- Human-readable, editable markdown files in an OKF bundle (Engram's source of truth is a SQLite file; Obsidian export is beta).
- Store-level optimistic concurrency (if-version) on a directory or S3; no single-writer SQLite file to sync.
- Server-maintained index.md/log.md, ADRs with supersession, untyped link graph with backlink boost, citations with byte ranges, MCP resources.
- Official MCP SDK, Streamable HTTP, a ten-tool surface, per-agent notebooks.

# Ideas for kbnook
1. **Review dates from note status**: kbnook already has `stale_after`; a per-type default (decision 6 months, bugfix 12) applied on write and a `needs_review` flag on search hits would match Engram's design. Cost: small; touches no ADR (metadata only).
2. **Candidate-duplicate hint on write**: kbnook already hints at duplicates; Engram returns concrete candidates with an explicit follow-up call. Keep as a hint, not a verdict relation, so ADR 7 (no relation records) holds. Cost: low.
3. **Tool profiles**: a `--tools=core` flag registering fewer tools for small-context clients. Cost: low; touches ADR 5 (ten tools) only as a subset.
4. **Pending-supersession via ADR links**: Engram's supersedes/conflicts annotations could map onto kbnook's ADR supersession links only. Do not add typed relations.

# Sources
- https://github.com/egdev6/engram (fork; API check of `parent`)
- https://github.com/Gentleman-Programming/engram (README.md, DOCS.md MCP Tools and Database Schema sections, docs/ARCHITECTURE.md, docs/TEAM-USAGE.md)
- internal/mcp/mcp.go, internal/llm/runner.go, go.mod in the upstream checkout (scratchpad/repos/engram-upstream/src)
- https://api.github.com/repos/Gentleman-Programming/engram/releases/latest
