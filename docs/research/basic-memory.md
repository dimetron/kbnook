---
type: Reference
title: "Basic Memory: local markdown knowledge graph served over MCP, with a SQLite index"
description: "Basic Memory keeps entities as markdown files with typed observations and typed relations indexed in SQLite (FTS plus local embeddings), where kbnook keeps untyped links, lexical search only and no database."
tags: [agent-memory, graph, markdown, mcp, python, research, sqlite, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Repo: github.com/basicmachines-co/basic-memory. Licence AGPL-3.0 (GitHub API; LICENSE file present), Python, ~5,100 stars, latest release v1.1.0 (2026-12-06), last commit 2026-12-23 (b8d4b54). Maintainer: Basic Machines (commits by Paul Hernandez).
- A markdown knowledge base that humans (Obsidian, any editor) and LLMs (MCP) both write. The files are the source of truth; a SQLite (or Postgres, in cloud) database is a rebuildable index. A paid hosted "Basic Memory Cloud" and Teams workspaces sit beside the local open-source engine.
- Heavy runtime: Python, FastAPI/FastMCP, SQLAlchemy, alembic, fastembed, sqlite-vec, file watcher (pyproject.toml).

# Memory model
- Unit: an **Entity** = one markdown file with frontmatter (`title`, `type`, `permalink`, `tags`). Body grammar: `## Observations` lines `- [category] text #tag (context)` and `## Relations` lines `- relation_type [[Target]]`. Bare `[[Target]]` or prose links index as `links_to`.
- So kbnook's note contains free markdown; Basic Memory parses observations and typed relations out of the body into index tables. Relation types are free-form single tokens (`requires`, `pairs_well_with`). No confidence or expiry fields in the README grammar.
- A schema system (`bm_schema_infer`, `bm_schema_validate`, `bm_schema_diff`, picoschema) infers and validates note structure per type.
- An `okf` CLI group exports and checks "OKF v0.2-compatible directory bundles" (`src/basic_memory/okf/`), i.e. OKF is an export target here, not the native format.

# Write path
- The LLM or human decides. The user asks "make a note on X"; the model calls `bm_write`. `bm_write` guards against accidental overwrite; `bm_edit` makes explicit changes (find/replace with `expected_replacements`, append, prepend, replace_section, insert_before/after_section).
- `bm_edit` accepts `expected_checksum` (from `bm_read`) to edit only the revision that was read; a server setting `require_note_checksum` makes it mandatory. This is optimistic concurrency, comparable to kbnook's if-version.
- A file watcher and startup scan index changes made by other processes or by hand; the indexer stamps `permalink:` into files. Every accepted change takes the next position in a per-project change journal (`bm_changes`).
- No LLM extraction in the server and no automatic consolidation. `bm import claude conversations` and other importers convert exported chat history to notes.

# Storage and retrieval
- Files on disk plus index DB: SQLite via aiosqlite (local) or Postgres/asyncpg (cloud). Search types in `bm_search`: `text` (FTS), `title`, `permalink` (with wildcards), `vector`/`semantic`, `hybrid`. Semantic search is on by default when dependencies are present, using FastEmbed local embeddings and `sqlite-vec` (OpenAI embeddings and Milvus are options). Results include the matched chunk text.
- Optional cross-encoder reranking (default model `jinaai/jina-reranker-v1-tiny-en`, or LiteLLM provider), off by default; it fails fast rather than falling back silently.
- Graph traversal: `bm_context` follows relations from a note (`memory://` URLs, depth and timeframe); `bm_graph` returns the whole project graph; `bm_recent` returns recent activity.
- Runtime dependencies: Python and a model download (fastembed) for default semantic search; no external LLM required.

# MCP and other interfaces
- Framework: FastMCP 4.2.7 on `mcp>=2,<3`. Transports: stdio (default), streamable-http (`--transport streamable-http`, path `/mcp`, default port 8000) and sse. MCP Events (`note.changed`) via `fastmcp-events`.
- Tools registered in the code: `bm_write`, `bm_read`, `bm_edit`, `bm_move`, `bm_delete`, `bm_search`, `bm_list`, `bm_find`, `bm_context`, `bm_graph`, `bm_observations`, `bm_changes`, `bm_recent`, `bm_project_list`, `bm_project_create`, `bm_project_delete` (needs server opt-in), `bm_schema_validate`, `bm_schema_infer`, `bm_schema_diff`, `bm_man`. Cloud adds `search` and `fetch` adapters. The README's list omits `bm_graph`, `bm_observations` and `bm_changes`; I took the names from `name="..."` in `src/basic_memory/mcp/tools/`.
- Every tool carries readOnly/destructive/idempotent/openWorld annotations; `BASIC_MEMORY_READ_ONLY=true` hides all write tools; `output_format="json"` available.
- CLI: `basic-memory` / `bm` with `project`, `config`, `doctor`, `status`, `tool` (CLI access to MCP tools), `import`, `okf`, `update`. Official packages for Claude Code, Hermes, OpenClaw, Pydantic AI; shared skills.

# Isolation, sharing and review
- Isolation by **project** (a named directory); a tool call names `project` or uses a default; workspace/project and UUID forms for cloud. Per-project cloud routing. No per-agent notebook concept.
- Sharing: local = Git/Syncthing yourself; Cloud = managed sync, Teams shared workspace (paid, README pricing "from $19/mo"). Auth for cloud via API key/JWT.
- Review: plain files, so git and Obsidian work; the change journal gives a replayable log. No approval step for writes.

# Compared with kbnook
It has, kbnook lacks:
- Typed relations and typed observations parsed from markdown; graph traversal (`bm_context`, `bm_graph`).
- Semantic (vector) and hybrid search, optional reranking, matched-chunk text in hits.
- File watcher so hand edits show up live; Obsidian compatibility; a change journal with `note.changed` events (MCP Events).
- Move/rename tool, schema inference and validation, imports from chat exports, read-only server mode, hosted cloud and teams.
- Checksum-guarded `bm_edit` (`expected_checksum`) and section-level edit commands.

kbnook has, it lacks:
- No database at all; versioned conditional-write store on local dir or S3 (Basic Memory needs a rebuildable SQLite index and a watcher).
- Single static binary, CGO=0, small dependency set; small dependency footprint, versus an AGPL-3.0 Python stack.
- Per-agent notebook isolation by default, OKF bundle with server-maintained index.md/log.md, first-class ADRs, note status/stale_after, citations with byte ranges, backlink-boosted BM25F, capture policy in server instructions, ten tools.

# Ideas for kbnook
1. **Section-aware `note_edit`** (replace_section / insert after heading): fewer find strings that fail on whitespace. Cost: moderate edit-engine work; no ADR change.
2. **Change journal read by position** (like `bm_changes`) so a second agent can catch up on a shared notebook without scanning `log.md`. kbnook's `log.md` already holds the data; cost: a cursor-based read, perhaps an argument on an existing tool (ADR 5).
3. **Server read-only mode flag** (`--read-only` hides write tools) for secondary clients on a shared notebook. Cost: low.
4. Do not copy: typed relations (ADR 7) and embeddings (ADR 4) conflict with kbnook's rules; the FTS5-on-large-notebooks fallback already covers scale.

# Sources
- https://github.com/basicmachines-co/basic-memory (README.md, pyproject.toml, docs/semantic-search.md)
- src/basic_memory/mcp/tools/{edit,changes,graph,search}.py, src/basic_memory/cli/commands/{mcp,okf}.py, src/basic_memory/okf/export.py (shallow clone at b8d4b54)
- https://api.github.com/repos/basicmachines-co/basic-memory (stars, licence, release)
