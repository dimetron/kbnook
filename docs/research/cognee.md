---
type: Reference
title: "cognee and cognee-mcp: knowledge graph plus vector memory with remember/recall/improve/forget"
description: "A Python platform that cognifies documents and agent sessions into a graph-plus-vector memory with an LLM, then distils session lessons into it, whereas kbnook keeps agent-written notes with no LLM, graph records or database."
tags: [agent-memory, graph, llm-extraction, mcp, python, research, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Repo: https://github.com/topoteretes/cognee, Apache-2.0, Python (>=3.10). Maintainer: Topoteretes. Checked 2026-12-26: about 34.2k stars; latest release v1.6.19 (2026-12-24); last push 2026-12-24 (commit 8cbd05c). Also in-repo: `cognee-mcp/`, a frontend, connectors, and a separate `cognee-integrations` repo for Claude Code/Codex/OpenClaw plugins and a Rust port `cognee-rs`.
- "AI memory platform for agents": ingest documents, conversations, code and DB rows; an LLM builds entities and relationships; agents call four operations: `remember`, `recall`, `improve`, `forget`. There is a session tier (fast cache) and a permanent graph tier per dataset.
- Research cited by the README: graph-free retrieval with graph-modified embeddings (arXiv 2610.18410) and a KG/LLM interface paper (2505.24478); not read here.

# Memory model
- Dataset: the permanent memory unit, holding data items, chunks, summaries, entities and relationships (a "knowledge graph") plus embeddings. Custom graph data models and OWL-style ontologies are supported (`modules/ontology`).
- Session memory: per-`session_id` cache of turns, questions, answers and feedback; `improve` later distils it into the graph. Code is indexed as a graph of symbols and dependencies (`code_search`).
- Metadata and review: `modules/provenance` (anchors, edge evidence, integrity, tombstones) and `modules/memory_revisions` + `modules/conflicts` (origins, revisions, heads, conflicts, tombstones; "inspect conflicts and persist an explicit choice of fact"). I read only module docstrings, not the logic, so how conflicts are detected is unverified.
- Relations: typed LLM-extracted edges between entities; graph can be expanded by neighbourhood depth.

# Write path
- `remember(data, dataset, session_id?)`: with no session, runs add + cognify + improve into the permanent graph (LLM extraction of entities, relations, chunks and summaries); with `session_id`, writes to session cache and syncs to the graph in the background. In the MCP server heavy writes run as background tasks, and `cognify_status` reports progress and errors.
- `improve`: reads a finished session (questions, answers, corrections, feedback via `add_feedback`) and writes lessons into permanent memory; also enriches the graph. Claude Code and Codex plugins run the loop with hooks: each turn into session memory, lessons distilled, injected at the next session start and on matching prompts.
- `forget(data_id | dataset_id | session_id | everything)` removes from relational, graph and vector stores; optional history cleaning. Decision of what to store: the agent or hook decides what to send; the LLM decides the graph content.

# Storage and retrieval
- Pluggable stores. Defaults in `.env.template`: SQLite for relational data (Postgres, Turso options), Kuzu for the graph (Neo4j, remote Kuzu), LanceDB for vectors (pgvector and others). Since 1.0 the README says the whole layer can run on one Postgres, but its Postgres-as-graph-store is labelled a demo feature (production version is "a licensed product").
- Needs an LLM and an embedding model; there is a "run without an API key" mode (README) that I did not inspect.
- `recall` auto-routes with an LLM-free rule table (quoted phrase, coding rules, code question, "how many", dated question, else hybrid) when no `query_type` is given. `SearchType` members include `CHUNKS`, `SUMMARIES`, `RAG_COMPLETION`, `HYBRID_COMPLETION` (default; passages plus entity neighbourhoods), `GRAPH_COMPLETION` and variants (CoT, context extension, decomposition, summary), plus `CYPHER`/`NATURAL_LANGUAGE`, disabled unless `ALLOW_CYPHER_QUERY=true`. Many modes have an LLM write the answer.
- Self-reported benchmark: BEAM 100K tokens 0.79, 10M tokens 0.67 (README; methodology in `cognee/eval_framework/beam/REPORT.md`, not read).

# MCP and other interfaces
- `cognee-mcp/src/server.py` (FastMCP). Transports: stdio (default), Streamable HTTP (recommended), SSE (legacy). HTTP/SSE have OAuth/API-key auth, DNS-rebinding and CORS guards. Modes: direct (embedded cognee), API mode (talks to a running Cognee FastAPI server), cloud mode.
- Tool names registered in code: `remember`, `recall`, `code_search`, `forget`, `improve`, `cognify_status`, `create_session`, `remember_turn`, `add_feedback`, `list_sessions`, `get_session`, `create_dataset`, `list_datasets`.
- Tool tiers: `COGNEE_MCP_TOOL_MODE` = `default` | `minimal` | `all`. By default `tools/list` advertises only tagged memory tools plus `search_tools`/`call_tool` (FastMCP tool-search transform), so a fresh agent sees a handful of tools; all remain callable by name.
- Agent scoping: with agent scoping on, each MCP client gets its own default dataset derived from the client name (`_agent_scoped_default_dataset`).
- Other: Python API, `cognee-cli remember|recall|forget`, REST, TypeScript SDK, local UI, Claude Code/Codex/OpenClaw plugins.

# Isolation, sharing and review
- Users and datasets with permissions (multi-user, `modules/users`); per-agent default datasets in MCP; sessions scoped by ID. Tombstones and revisions give a history; conflict inspection exists in the revision store. Ontology editor and plugin surfacing "a colleague's conflicting change" appear in the README demo (self-described). Human review is by those tools; nothing like a write-approval queue was verified.

# Compared with kbnook
It has, kbnook lacks:
- LLM entity and relation extraction into a typed graph, Cypher/graph traversal, ontologies, code graph.
- Session tier with end-of-session distillation (`improve`) and feedback signals; LLM-free auto-routing of query type.
- Multi-user permissions, conflict records between revisions, tombstones, usage logging.
kbnook has, it lacks:
- No LLM or database; one static binary; plain markdown notes that a human can read and edit.
- Fixed ten-tool surface with `notebook` defaulting to the agent's own; Cognee has 13 tools and a search-transform layer to hide them.
- Deterministic BM25F with citations, ADR notes and a server-written log.

# Ideas for kbnook
1. Session-end distillation prompt: ship an MCP prompt `notebook_session_end` (or a capture-policy sentence) telling the agent to review its session for corrections, decisions and preferences and write them with `note_write`/`note_edit`. This is `improve` with the LLM work on the calling side. Cost: text only; no ADR. If clients support MCP sampling, the server could request it, but that adds a client dependency; mark it optional.
2. Per-client default notebook derived from the MCP `clientInfo.name` (Cognee's agent scoping). kbnook already gives each session its own notebook; check whether the name comes from config or from the client. Cost: small; touches the "session's own notebook" rule only if the derivation changes.
3. Tool-surface reduction is not needed at ten tools, but note Cognee's tiering (`default`/`minimal`/`all`) as a precedent if the surface grows. None to do now.
4. Conflict marking: when two notes disagree, an agent adds a `conflicts-with` link line in the note body and `status: draft`; search shows it via backlinks. Cost: convention only; stays within ADR 7 (untyped links).

# Sources
- https://github.com/topoteretes/cognee (README.md, pyproject.toml, .env.template)
- https://github.com/topoteretes/cognee/blob/main/cognee-mcp/src/server.py, tool_registry.py, README.md
- https://github.com/topoteretes/cognee/blob/main/cognee/modules/search/types/SearchType.py
- https://github.com/topoteretes/cognee/tree/main/cognee/modules/memory_revisions, conflicts, provenance (docstrings only)
- https://api.github.com/repos/topoteretes/cognee (stars, release, push date)
- Not read: docs.cognee.ai, arXiv papers, cognee-integrations repo.
