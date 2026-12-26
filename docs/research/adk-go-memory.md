---
type: Reference
title: "adk-go-memory and Google ADK-Go memory.Service: session-derived memory for Go agents"
description: "A Go library (plus the host framework's own memory.Service interface and backends) that turns session events into searchable memory, using LLM extraction and vectors in the third-party package, unlike kbnook's agent-authored notes with no LLM or embeddings."
tags: [adk, agent-memory, go, llm-extraction, research, sqlite, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
Two things are covered, deliberately in one file.
- **Google ADK-Go's `memory.Service`** (https://github.com/google/adk-go, Apache-2.0, about 9,100 stars, latest release v2.11.0 on 2026-12-18, last push 2026-12-25; maintainer Google). Package `google.golang.org/adk/v2/memory`: an interface plus three backends.
- **`github.com/ieshan/adk-go-memory`** (MPL-2.0, Go, 0 stars, latest release v1.0.8 on 2026-06-05, last push the same day; single maintainer ieshan). A third-party implementation of that interface, with LLM-powered "observation" extraction, sqlite-vec plus FTS5 hybrid search and user "peer cards". Very small project; its README claims "production-grade", which I did not test.
- I could not fetch adk.dev (host blocked in the sandbox); the ADK part comes from the adk-go source at commit 6b958d3. The third-party part comes from commit 86e53c8 of its repo.
- Version mismatch to note: adk-go-memory pins `google.golang.org/adk v1.4.0` and its `Service` has only `AddSessionToMemory`, `SearchMemory` and `Close`. ADK-Go v2's interface now also requires `AddEventsToMemory`, `AddMemory` and `DeleteMemory`, so the library does not satisfy the v2 interface as it stands (my reading of the two sources; not compiled).

# Memory model
- ADK `memory.Entry`: `ID`, `Content` (a genai.Content), `Author`, `Timestamp`, `CustomMetadata`. Scope is always (AppName, UserID). Memory is the long-term, cross-session layer; the session is the short-term layer.
- adk-go-memory `Observation` (`adapter/adapter.go`): `Content` (a distilled fact), `Level`, `SessionID`, `UserID`, `AppName`, `Tags`, `TimesDerived`, `CreatedAt`, `Embedding`. Levels and base scores: explicit 0.9, deductive 0.7, inductive 0.5, contradiction 0.3; score gets a log boost from `TimesDerived`, capped at 0.3.
- "Peer card": a per-user profile of up to 40 scored facts, rendered into context. "Working representation": semantic hits + most-derived + most recent, each with a budget.
- No links, graph or typed relations between observations.

# Write path
- ADK: the application calls `AddSessionToMemory(session)` (whole session, repeatable) or `AddEventsToMemory` (incremental). The built-in backends store raw events, not distilled facts; Vertex AI Memory Bank is the backend that derives memories (server side, Google). `AddMemory` (direct entry write) and `DeleteMemory` exist in the v2 interface; the in-memory backend's `AddMemory` and the SQLite backend's `AddMemory`/`DeleteMemory` are documented as unsupported (code comments).
- adk-go-memory: `Service.AddSessionToMemory` calls a `Deriver`, which sends the transcript to an LLM with a fixed extraction prompt, expects JSON observations, then dedups: a near-duplicate (vector cosine >= 0.92, FTS score >= 0.85, or RRF threshold) increments `TimesDerived` instead of inserting. A compaction plugin and background compactor summarise long sessions; it tracks the last compacted index per session.
- Agent tools: ADK ships `preload_memory` (inject on each request) and `load_memory` tools (`tool/preloadmemorytool`, `tool/loadmemorytool`). adk-go-memory adds `search_memory` and `preload_memory` tools. None lets the agent write a memory explicitly; writing is a host-application step after a session.

# Storage and retrieval
- ADK in-memory service: words-in-common ranking over event text (Unicode-aware word splitting, substring match for non-ASCII), no persistence.
- ADK `sqlitememory`: SQLite with an FTS5 table, ranked `bm25(...)` then newest first, with a LIKE fallback for unspaced scripts; uses the pure-Go `glebarez/sqlite` driver (no CGO, per go.mod). Events only; no embeddings.
- ADK `vertexai` (Memory Bank on an Agent Engine instance) and `vertexairag` (Vertex RAG): managed Google services.
- adk-go-memory: map-based store (pure Go, tests) or SQLite submodule with `sqlite-vec` (`vec0` table) and FTS5, which needs CGO and the `sqlite_fts5` build tag. Hybrid search is Reciprocal Rank Fusion of vector and FTS. Embeddings are 1536-dimensional and come from a caller-supplied `EmbeddingFunc`; without it only FTS is used.
- Runtime needs: an LLM for the Deriver, an embedding function for vectors.

# MCP and other interfaces
- No MCP server in adk-go-memory. ADK-Go can consume MCP tools (`tool/mcptoolset`) but the memory service is a Go interface, not a protocol.
- Interfaces: Go API (`memory.Service`, `Provider`, `RepresentationManager`, `PeerCard`), ADK tools above. ADK also exposes memory through its runner and launcher (web UI, API server).

# Isolation, sharing and review
- Scoped by (app, user) in ADK; adk-go-memory adds session ID and shares memory across sub-agents in one process (README examples). No auth, no multi-writer concurrency control, no history or review step; observations are overwritten only through the dedup counter. No forgetting beyond compaction.

# Compared with kbnook
It has, kbnook lacks:
- Automatic extraction of facts from transcripts (LLM) and automatic dedup counting.
- Embedding-based and hybrid (RRF) retrieval; FTS5 `bm25` in ADK's sqlitememory.
- Confidence levels and a derive count as ranking signals; per-user profile card; context assembly with budgets; compaction of long sessions.
- A framework-standard interface (`memory.Service`) so agents built on ADK-Go plug in a backend; managed Vertex Memory Bank option.

kbnook has, it lacks:
- Human-readable, editable markdown notes with stable IDs, links, backlinks, ADRs, index.md and log.md.
- An MCP surface usable from any client; stdio and HTTP transports; S3 storage; optimistic concurrency.
- No LLM and no embeddings required; deterministic BM25F with citations; CGO-free (adk-go-memory's SQLite path needs CGO).
- Agent-controlled writes, so what is stored is what an agent chose to state, with status and staleness.

# Ideas for kbnook
1. A kbnook adapter that implements ADK-Go's `memory.Service` over MCP or the CLI (`AddSessionToMemory` could store a session summary note; `SearchMemory` maps to `note_search`). Cost: a separate small module outside this repo; no ADR touched. Useful only if users build on ADK.
2. A derive-count style signal: when an agent writes a note that closely matches an existing one, kbnook already hints at duplicates; recording a "reaffirmed" counter would mimic `TimesDerived`. Cost: small, but adds a frontmatter field and write-side logic; probably not worth it versus telling the agent to edit in place.
3. Embeddings and an LLM deriver: do not adopt; contradicts ADR 4. Keep as an optional client-side concern.

# Sources
- https://github.com/ieshan/adk-go-memory (README.md, service.go, deriver.go, adapter/adapter.go, adapter/sqlite/, tools.go, preload_tool.go, go.mod)
- https://github.com/google/adk-go (memory/service.go, memory/inmemory.go, memory/sqlitememory/, memory/vertexai/, examples/tools/loadmemory/main.go)
- https://api.github.com/repos/ieshan/adk-go-memory, /repos/google/adk-go and their /releases/latest
- Not read: pkg.go.dev page and adk.dev/sessions/memory (blocked); the README claim table "Limitations addressed" is the project's own.
