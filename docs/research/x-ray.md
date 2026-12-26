---
type: Reference
title: "X-Ray: Go agent-memory substrate with typed MemoryCell items and a code graph"
description: "A Go memory server (Kubernetes CRDs or SQLite) of typed, scoped, confidence-tagged items searched by hybrid keyword plus embedding ranking, unlike kbnook's untyped markdown notes with lexical-only search and no database."
tags: [agent-memory, go, graph, kubernetes, mcp, research, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repo: https://github.com/triageagent-dev/x-ray. Licence Apache-2.0. Language Go (UI in TypeScript). 14 stars. Latest release v2.22.2 (2026-12-23); last push 2026-12-24 (checked 2026-12-26 through the GitHub API). Maintainer: the triageagent-dev organisation (ADR author named in docs: Denys Vasyliev).
- The local checkout at kbnook/tmp/xray-memory is at commit fbc2b5f (2026-09-28), about three months behind. This note uses a fresh clone at 9f33dc2 (2026-12-24); the older checkout lacks the tenant server, ADRs 043+ and the `Origin` provenance rules.
- Correction to the usual description: the "CoALA-typed cells" idea was tried on a branch and abandoned. ADR-035 says domain typing is a UI mapping from (kind, tag) to a display category and the backend stays a generic store.
- Two products in one binary: authored memory (typed items) and derived memory (a tree-sitter code/doc/manifest graph). Only the first is comparable to kbnook.

# Memory model
- Unit: an item, stored in a cluster as a `MemoryCell` custom resource (`xray.triageagent.dev/v1`, `api/v1/memorycell_types.go`), or as a row in SQLite, or in-process (`pkg/memory`, `pkg/memstore`).
- Fields: `id`, `kind`, `scope`, `subject`, `title`, `content` (Markdown), `confidence` (high/medium/low), `status`, `evidenceRefs`, `tags`, `supersedes`, typed `links` (`toId`, `relation`, `weight`, `evidenceRefs`), `createdAt`, `updatedAt`, `staleAfter`, `eventDate`, an embedding, an `origin`, and a data map (images, `data.refuted`).
- Kinds (README): stable_fact, event, note, system_identity, operational_pattern, active_concern, watch_item, hypothesis, recent_change, unknown. The engine knows six by name (`pkg/memstore/kinds.go`); the host declares the rest as a vocabulary. Kinds decide decay: hypothesis and unknown decay quickly, watch_item ranks higher while active.
- Scope is the privacy axis (ADR-037): `public` or `private`; a private item is readable only by callers passing the owning `subject`. The earlier `agent_note` kind was replaced by `note` + `private`.
- Provenance: a write that names a person is `human`; anything else is `derived`. A model's write never replaces a person's (supersede and refute enforce this).
- Relations: explicit typed, weighted links between cells plus `evidenceRefs`/`supersedes` chains. Unlike kbnook (untyped links only, ADR 7), relations carry a name and weight.

# Write path
- The agent decides, through MCP `upsert_memory` (create, or update when `id` is given). There is no server-side LLM extraction. ADR-020 records that the reflection and knowledge loops were removed: "consolidation is done by the calling agent through `upsert_memory`".
- Lifecycle tools: `expire_memory` (out of date, status stale), `refute_memory` (wrong; also retires every model-written cell citing it by evidence ref or link, one hop), `supersede_memory` (writes the replacement, retires the old one), `consolidate_memory` (reports clusters of near-duplicate cells; `apply=true` retires the restatements).
- Dedup: search collapses near-duplicate facts (`pkg/memstore/neardup.go`); consolidation is explicit.
- Tenant server option: it can write a tenant's memory out as Claude Code's own Markdown memory files (`-memory-flush-dir cc=$HOME/.claude/projects`) and read them back (ADR-070).
- Expired items (`staleAfter`) are swept; with several replicas one leader runs the sweep.

# Storage and retrieval
- Backends (ADR-071, "one store two backends"): `MemoryCell` objects in etcd on Kubernetes, or a SQLite file (`modernc.org/sqlite`, pure Go) for the local tenant server. An in-process mirror serves reads.
- Search (ADR-030, `pkg/memstore/searcher.go`): a lexical ranker (with stopword handling, trigram, a distinctiveness weight per query word) fused with embedding similarity by Reciprocal Rank Fusion; exact matches are a third list. README says semantic search is exact cosine over all candidates with no index rebuild; ADR-020/023 describe an in-process HNSW graph, so the README is the later statement. Without an embedding endpoint it falls back to keyword search.
- Runtime needs: an embeddings endpoint (llama.cpp/Ollama/vLLM; default `http://localhost:8090`, nomic at 256 dimensions) for semantic search. Gemini Live is needed only for the voice feature. The code-graph build needs CGO (tree-sitter); serving does not.
- Code graph: Go plus ten languages, Markdown and YAML become a per-repository graph with resolved call/import edges; tools `search_graph`, `search_graph_docs`, `get_graph_node`, `get_graph_impact`, `get_graph_risk`, `get_graph_stats`, `update_code_graph`. Snapshots can be age-encrypted.

# MCP and other interfaces
- MCP library: `github.com/mark3labs/mcp-go` v0.58.0, not the official SDK. Transport: streamable HTTP only.
- Memory-server tools (`internal/xray/mcpserver.go`): `get_memory` (counts by kind plus summary), `fetch_memory`, `recent_memory`, `list_memory`, `search_memory`, `upsert_memory`, `refute_memory`, `consolidate_memory`, `expire_memory`, `supersede_memory`, `get_memory_context`, `delete_memory`. Result ceilings are configurable per tool (ADR-051).
- Tenant server paths: `/mcp`, `/mcp/t/<tenant>`, `/mcp/admin`. Admin tools: `tenant_list/create/set_flush_dir/delete`, `agent_list/create/grant/revoke_grant/rotate/set_ttl/delete`. Skills via `list_skills`/`get_skill`.
- Also REST `/v1`, a server-sent-events stream of recall "hit" and write "change" events, a Gemini Live voice WebSocket, an embedded web UI, a Go SDK (`pkg/xray`, typed calls, `*xray.ToolError`), and an ADK-Go save tool (`xrayadk.SaveTool`).

# Isolation, sharing and review
- Scope plus subject for private memory; tenants (`mem.<tenant>`) on the tenant server, with agent tokens (hash stored) and per-agent tenant grants (ADR-066, 069).
- Memory server auth: GitHub, Entra or Google sign-in, optional org/team restriction, OAuth 2.1 for MCP with read and write scopes (ADR-034), or a shared token. An OAuth token naming a person makes writes `human`. Loopback tenant mode needs no token.
- History: cells are retired, not deleted (status stale/superseded/refuted), so the chain is auditable; etcd audit applies in a cluster. No human review queue; ADR-020 once described a three-tier approval pipeline, but its scope note says the loops were removed. I did not find a current approval step.

# Compared with kbnook
It has, kbnook lacks:
- Semantic (embedding) search fused with lexical by RRF.
- Per-item confidence, `kind` vocabulary with kind-specific decay, `eventDate`, and expiry that is enforced (swept), not just a `stale_after` hint.
- Typed weighted links and evidence refs; refutation that cascades to dependent cells.
- Provenance-based write protection (a model cannot overwrite a human's item).
- Near-duplicate consolidation tool; recall event stream and live UI; code graph; OAuth 2.1; tenant/agent admin; Kubernetes-native store.

kbnook has, it lacks:
- Plain markdown files (OKF) a human can read and edit; no database, no embedding service, no LLM anywhere.
- Official MCP SDK, stdio transport, single static CGO=0 binary (X-Ray's code-graph build needs CGO).
- Optimistic concurrency with if-version writes, citations (note ID + byte range), server-maintained index.md/log.md, first-class numbered ADRs, find/replace note edits, per-notebook isolation as the unit.
- A ten-tool surface (X-Ray has 12 memory tools plus graph and admin tools).

# Ideas for kbnook
1. A `refuted`/`superseded` note status that hides a note from search by default and records the reason, with notes that link to it flagged in the result. Cost: small; touches status values only, no ADR conflict (links stay untyped).
2. Distinguish human-written from agent-written notes in frontmatter (kbnook already has a generated-by actor) and refuse an agent overwrite of a human note without an explicit flag. Cost: small rule in `internal/notebook`; no ADR conflict.
3. A read-only duplicate report (`note_search` already hints at duplicates; X-Ray's `consolidate_memory` reports clusters). Cost: moderate; would stay inside "no LLM" if it uses BM25 similarity. Must not add an eleventh tool (ADR 5): fold it into an existing tool's output.
4. Optional embeddings: not recommended. It would break ADR 4 and CGO=0 expectations.

# Sources
- https://github.com/triageagent-dev/x-ray (README.md, CHANGELOG.md)
- docs/adr/020-associative-memory-architecture.md, 030, 034, 035, 037, 051, 066, 069, 070, 071 in the same repo
- api/v1/memorycell_types.go, internal/xray/mcpserver.go, pkg/memstore/kinds.go, pkg/memstore/searcher.go, internal/codegraph/tenantadmin/admin.go, go.mod
- https://api.github.com/repos/triageagent-dev/x-ray and /releases/latest
