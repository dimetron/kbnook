---
type: Reference
title: "MemOS: Python memory operating system with MemCubes, a graph store and a scheduler"
description: "A Python platform (plus a TypeScript local plugin) that extracts memories from conversations with an LLM into a Neo4j graph and Qdrant vectors, grouped in per-user MemCubes with an asynchronous scheduler, unlike kbnook's agent-written markdown notes on plain files."
tags: [agent-memory, graph, llm-extraction, mcp, python, research, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repo: https://github.com/MemTensor/MemOS. Licence Apache-2.0. Language: Python core (package `MemoryOS`, version 2.0.36) plus a TypeScript local plugin under `apps/memos-local-plugin`. About 12,700 stars (GitHub API, 2026-12-26). Latest GitHub release v2.0.36 (2026-11-09); last push 2026-12-25; created 2025-07-06. Maintainer: MemTensor (the README links the paper arXiv:2507.03724).
- It is a memory service for LLM applications: add messages, an LLM reader turns them into structured memories in a graph and vector store, a scheduler reorganises them, and search runs hybrid retrieval. A hosted cloud API, a self-hosted REST server, and agent plugins (OpenClaw, Hermes, DeepSeek Harness) share the name.
- Four entry points per the README: Cloud API (API key, hosted), Self-host (`docker compose up`: MemOS API + Neo4j + Qdrant), MemOS Cloud Plugin for OpenClaw, and a Local Plugin (local SQLite, no cloud).

# Memory model
- **MemCube** (`src/memos/mem_cube/general.py`): "a box for loading and dumping" up to four memory kinds: text memory (`text_mem`), activation memory (`act_mem`, KV-cache for the model), parametric memory (`para_mem`, LoRA weights), and preference memory (`pref_mem`). A cube can be dumped to and loaded from a directory. Multi-cube: a user reads and writes several cubes (`readable_cube_ids`, `writable_cube_ids`).
- Textual memory item (`memories/textual/item.py`): `memory` text, `key`, `memory_type` (WorkingMemory, LongTermMemory, UserMemory, OuterMemory, ToolSchemaMemory, ToolTrajectoryMemory, RawFileMemory, SkillMemory, PreferenceMemory, Context), `status` (activated, resolving, archived, deleted), `confidence`, `source` (conversation, retrieved, web, file, system), `tags`, `visibility` (private, public, session), `version`, `history` of archived versions (with `update_type`: conflict, duplicate, extract, unrelated, feedback), `evolve_to`, `sources` (the source messages, files, images), `embedding`, `usage`, timestamps. Provenance and versioning are richer than kbnook's.
- Relations: nodes in a graph database with detected edges; `relation_reason_detector.py` finds pairwise CAUSE, CONDITION, CONFLICT and RELATE links and infers fact nodes from them. This is a typed graph, which kbnook declined (ADR 7).
- Local plugin (separate design, `apps/memos-local-plugin/ARCHITECTURE.md`): L1 traces from episodes, L2 cross-task policies, L3 world models, and callable skills, with reward-based scoring (algorithm named V7 in the docs). I read the architecture file only.

# Write path
- Mostly LLM-driven. `POST /product/add` takes chat messages; the reader (`mem_reader/`) extracts memories with an LLM, optionally asynchronously (`async_mode`); the memory manager dedups, archives conflicting versions and links nodes. Ingestion can run in a fast mode and a refined mode (`is_fast` flag; I did not trace the full pipeline).
- `MemScheduler` runs background jobs (reorganisation, reasoning about relations, working-memory refresh); the REST API exposes `scheduler/wait` and a stream of progress.
- Feedback: `POST /feedback` takes natural-language correction and updates, supplements or replaces memories (`mem_feedback/`). There is also a `dream` module; I did not read it.
- Direct edits: `add_memory`, `update_memory`, `delete_memory`, `delete_all_memories` are MCP tools too (below). In the local plugin, capture happens through agent lifecycle hooks and the adapter, as in claude-mem.

# Storage and retrieval
- Self-host stack: Neo4j (community or enterprise; PolarDB and Postgres graph backends also present in `graph_dbs/`) for the memory graph; Qdrant or Milvus for vectors; an LLM and an embedder (OpenAI-compatible by default); Redis-style queues for the scheduler per the config template (not verified). Heavy runtime: three services plus an LLM.
- Search (`tree_text_memory/retrieve/`): graph recall with vector similarity and an enhanced BM25 retriever, optional reranker, optional internet retrieval (Bocha, Tavily, Xinyu), task-goal parsing, advanced multi-step searcher. Local plugin: three-tier retrieval (skills, traces with tag pre-filter, world models) with RRF fusion and MMR diversity; local SQLite with FTS5 and vectors (README says "hybrid retrieval (FTS5 + vector)").
- Benchmarks (README, self-reported): LoCoMo 88.83, LongMemEval 89.20, and others, evaluated through the project's own OmniMemEval; OpenClaw task completion 36.63% to 50.87%; 72% lower token use for the cloud plugin. Not reproduced.

# MCP and other interfaces
- MCP server (`src/memos/api/mcp_serve.py`, FastMCP; transports stdio, http, sse). Tools found: `chat`, `create_user`, `create_cube`, `register_cube`, `unregister_cube`, `search_memories`, `add_memory`, `get_memory`, `update_memory`, `delete_memory`, `delete_all_memories`, `clear_chat_history`, `dump_cube`, `share_cube`, `get_user_info`, `control_memory_scheduler`.
- REST (`/product/...`): `add`, `search`, `create_cube`, `get_all`, `get_memory`, `get_memory_by_ids`, `feedback`, `chat/complete`, `chat/stream`, scheduler endpoints. Python SDK (`MOS`, `MemCube`), CLI (`memos`), hosted API with `mpg-` keys, agent plugins.

# Isolation, sharing and review
- Users own cubes; cubes are the isolation and sharing unit (`share_cube`, `register_cube`); items carry `visibility`. Auth middleware exists in `api/middleware/auth.py` (details not read). Versioned memory with archived history and `status`; natural-language feedback is the correction path. No human review queue for writes found; the plugin has a local viewer.

# Compared with kbnook
It has, kbnook lacks:
- LLM extraction from conversations, async ingestion and background reorganisation.
- Typed graph relations (cause, condition, conflict, relate), version history per memory with update reasons, confidence, visibility, usage counts.
- Vector plus graph plus BM25 retrieval with reranking; multimodal memories; skill and preference memory; KV-cache and LoRA memory kinds.
- Cube-level sharing between users; hosted service; REST and Python SDK.

kbnook has, it lacks:
- No Neo4j, Qdrant, LLM or embedder to run; one binary over files or S3.
- Notes a person can read, diff and edit; stable path IDs; ADRs; log of changes; optimistic concurrency for several writers.
- Notebook = OKF bundle, portable between tools, whereas a MemCube dump is a MemOS format.
- A smaller MCP surface designed for a coding agent (10 tools versus 16 here, whose tools mix admin and chat).

# Ideas for kbnook
1. Record per-note change history in the note's own log entries: kbnook has log.md, but a "reason for change" field (MemOS `update_type`: duplicate, conflict, feedback) on `note_edit` and `note_write` would make log.md searchable by cause. Cost: small optional argument; no ADR conflict.
2. A "visibility" notion between notebooks is already handled by named shared notebooks; do not add per-note visibility.
3. Typed graph, LLM extraction and background scheduler: not recommended (ADR 4, ADR 7); each needs services kbnook avoids.
4. Share a notebook as a read-only view: an access flag on a named notebook, comparable to `share_cube`. Cost: moderate; needs auth, which kbnook's HTTP transport leaves to deployment.

# Sources
- https://github.com/MemTensor/MemOS: README.md, pyproject.toml, src/memos/mem_cube/general.py, src/memos/memories/textual/item.py, src/memos/memories/textual/tree_text_memory/ (organize/, retrieve/), src/memos/api/mcp_serve.py, src/memos/api/routers/server_router.py, src/memos/graph_dbs/ and vec_dbs/ listings, apps/memos-local-plugin/ARCHITECTURE.md
- https://arxiv.org/abs/2507.03724 (cited in README; not read)
- https://api.github.com/repos/MemTensor/MemOS and /releases/latest
- Not read: docs at memos-docs.openmem.net; the `dream`, scheduler and auth internals.
