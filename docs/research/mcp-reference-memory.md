---
type: Reference
title: "MCP reference memory server: entities, relations and observations in one JSONL file"
description: "The official MCP \"knowledge graph memory\" server stores free-form entities with typed relations and string observations in a single JSONL file with substring search, where kbnook stores markdown notes with ranked search and untyped links."
tags: [agent-memory, graph, jsonl, mcp, research, typescript]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repo: github.com/modelcontextprotocol/servers, directory `src/memory`; published on npm as `@modelcontextprotocol/server-memory` (package.json version 2.2.4). Monorepo: ~93,000 stars, latest repo release v2.10.0 (2026-12-25), HEAD aeb33c4 (2026-12-25). Language TypeScript (Node 24+). Maintainers: the MCP project (recent changes by Cliff Hall).
- Licence: the repo LICENSE says the project is moving from MIT to Apache-2.0, with some contributions still MIT; GitHub reports "NOASSERTION".
- The README calls it "a basic implementation of persistent memory using a local knowledge graph". It is a reference example, not a product, but it is the default most clients meet first, and its graph vocabulary (entity / relation / observation) is what kbnook ADR 7 declines.

# Memory model
- **Entity**: `name` (unique id), `entityType` (free string), `observations: string[]`.
- **Relation**: directed `{from, to, relationType}` triple, "always in active voice" (e.g. `works_at`). Identity is the (from, to, relationType) tuple.
- **Observation**: an atomic string attached to an entity. No timestamps, confidence, provenance, status or expiry; no ids on observations (deleted by exact string match).
- The graph is the only structure. It is typed and relational in a way kbnook's links are not, but it carries no prose documents.

# Write path
- The calling model decides, guided by whatever system prompt the user adds (README shows a "Remembering..." chat-personalisation prompt that categorises identity, behaviours, preferences, goals, relationships). The server has no extraction, no LLM, no hooks.
- Tools are explicit CRUD: create (entities, relations), add observations, delete (entities with cascade, observations, relations). `create_entities` skips existing names and reports `skipped`; `add_observations` fails the whole call if any entity is missing; deletes are idempotent and report counts. Duplicate strings within an entity are stored once.
- Writes are whole-file: read all, change, write a temp file, rename (atomic save). With several client processes on one file, an exclusive `<file>.lock` (with stale-lock recovery after 30 s, refresh every 15 s, 60 s acquire timeout) serialises writers; docs say this needs a filesystem with exclusive-create semantics.
- Optional limits: `MEMORY_MAX_ENTITIES`, `MEMORY_MAX_RELATIONS`, `MEMORY_MAX_FILE_BYTES` refuse growth beyond a cap; deletes are never refused.
- No update-in-place for an observation (delete then add), no dedup beyond exact strings, no forgetting policy.

# Storage and retrieval
- One JSONL file (`memory.jsonl`, `MEMORY_FILE_PATH`; a legacy `memory.json` is migrated). Each line is `{"type":"entity"|"relation",...}`. Lines the server cannot parse are kept and written back unchanged but unreachable via tools.
- Retrieval: `search_nodes` is a case-insensitive **substring** match over entity name, type and observation text (code at index.ts around line 1700), no ranking, no stemming, with optional `limit` and `observationLimit`. `open_nodes` fetches by exact name. `read_graph` returns everything (filter by `entityTypes`, shorten with `observationLimit`).
- Each call reads the whole file, so cost grows with graph size (the README says so and recommends the caps). No index, no embeddings, no database.

# MCP and other interfaces
- Tools (9): `create_entities`, `create_relations`, `add_observations`, `delete_entities`, `delete_observations`, `delete_relations`, `read_graph`, `search_nodes`, `open_nodes` (from the README and nine `registerTool` calls in index.ts).
- Resource: `memory://knowledge-graph` (JSON); write tools emit `notifications/resources/updated`. Supports both 2025-era and 2026-07-28 protocol subscription styles per the README.
- Transports: stdio (default) and Streamable HTTP via `--transport streamable-http` on `127.0.0.1:3001/mcp` (browser cross-origin requests refused; `HOST`/`PORT`). Docker image and npx instructions. Built on the `@modelcontextprotocol/server` v2 packages. Annotations are declared on write tools (`readOnlyHint: false`, `destructiveHint: false`).
- No CLI beyond launching the server; no prompts.

# Isolation, sharing and review
- None built in: one file = one graph = one namespace. Isolation means pointing each client at its own `MEMORY_FILE_PATH`. Sharing means several processes on one file under the lock file. No auth on stdio; the HTTP mode binds loopback by default.
- No history or versioning (users can put the file in git); no review of writes.

# Compared with kbnook
It has, kbnook lacks:
- First-class typed relations and entity types, queryable together (`open_nodes` returns the relations between requested nodes).
- Write-time size caps (entities, relations, bytes) and an `observationLimit` overview mode for large graphs.
- A single resource that exposes the whole memory with live update notifications.
- Zero-infrastructure adoption: it is the example every MCP client documents, with Docker/npx recipes.

kbnook has, it lacks:
- Documents, not strings: markdown notes with frontmatter, status, stale_after, actor, human-editable and diffable per note.
- Ranked search (BM25F with citations) instead of substring matching; bounded `limit`/`cursor` on every list.
- Per-write conditional versioning (if-version) rather than whole-file rewrite under a lock file; S3 backend; HTTP transport on the official Go SDK.
- Notebooks (isolation per agent), ADRs, index.md/log.md, resources per note, a capture policy in server instructions, a CLI over the same operations.

# Ideas for kbnook
1. **Optional growth caps per notebook** (max notes, max bytes) that refuse a write with an explanatory error; cost low, no ADR conflict; protects the in-memory BM25 index, which is rebuilt in RAM.
2. **A one-line overview mode for `note_list`/search** (titles and counts only, like `observationLimit: 0`): kbnook already bounds output; only worth it if agents struggle with large notebooks.
3. Not worth copying: typed relations (ADR 7), whole-file rewrites, substring search. Useful as a reminder of the lock-file failure modes (stale lock, network filesystems) that conditional writes avoid.

# Sources
- https://github.com/modelcontextprotocol/servers/tree/main/src/memory (README.md, index.ts, package.json, CHANGELOG.md, read in a shallow clone at aeb33c4)
- https://github.com/modelcontextprotocol/servers (LICENSE)
- https://api.github.com/repos/modelcontextprotocol/servers (stars, release)
