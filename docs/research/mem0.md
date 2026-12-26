---
type: Reference
title: "mem0 and OpenMemory: LLM-extracted fact memory layer with vector search"
description: "A Python/TypeScript memory library that runs an LLM over conversations to extract short facts stored as embeddings, unlike kbnook's agent-written markdown notes with no LLM or vectors in the server."
tags: [agent-memory, llm-extraction, mcp, python, research, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repo: https://github.com/mem0ai/mem0, Apache-2.0, Python (plus a TypeScript SDK in `mem0-ts/`, a CLI, a FastAPI self-host server and many agent plugins). Maintainer: Mem0 (YC S24 company).
- Checked 2026-12-26: about 71k GitHub stars; last push 2026-12-16 (commit 01e7109); GitHub's "latest release" is `ts-v3.3.1` (2026-09-25), so Python release tags are not what the API calls latest.
- "Memory layer" for assistants: you pass conversation messages to `Memory.add`, an LLM distils facts, and `Memory.search` returns the relevant ones. There are three forms: the OSS library, a self-hosted server (`server/`, Docker) and the hosted Mem0 Platform (proprietary features, including graph memory).
- OpenMemory: this checkout contains no `openmemory/` directory. `docs/docs.json` redirects `/openmemory/*` to the intro page and one URL to a mem0.ai blog post ("introducing-openmemory-mcp"). I could not verify from this repo what OpenMemory's code looked like; treat it as a former local-first MCP front end for the same engine, now superseded by the hosted MCP server (`https://mcp.mem0.ai/mcp`) and the plugins under `integrations/`.

# Memory model
- Unit: one fact as a self-contained sentence (`payload.data`) with an embedding. Records carry `hash` (MD5 of the text), `created_at`, `updated_at`, `user_id`, `agent_id`, `run_id`, `actor_id`, `role`, optional `attributed_to`, free metadata and an optional `expiration_date` (YYYY-MM-DD; `search` skips expired items unless asked).
- Types: ordinary facts; "procedural memory" (`memory_type="procedural_memory"`, needs `agent_id`, summarises an agent's steps via an LLM); raw-message mode when `infer=False`.
- Relations: v3 (April 2026 algorithm) has a separate entity store. Entities found in each memory are extracted, embedded and linked to memory IDs; at search time they boost scores. This is a retrieval aid, not a typed graph. The older `enable_graph`/Neo4j graph store was removed from OSS in v3 (`docs/migration/oss-v2-to-v3.mdx`); graph memory is a Platform feature now. The extraction prompt can also emit `linked_memory_ids`.
- No confidence score. Provenance is partial: `actor_id`, `role`, `attributed_to` and a per-memory history table.

# Write path
- `Memory.add(messages, user_id=|agent_id=|run_id=)` (`mem0/memory/main.py`, `_add_to_vector_store`). Phases: load the last 10 stored messages for the session (SQLite); retrieve the top 10 existing memories by embedding; replace their UUIDs with small integers ("anti-hallucination"); one LLM call with `ADDITIVE_EXTRACTION_PROMPT` returning JSON `{"memory": [...]}`; batch-embed; drop MD5 hash duplicates against the retrieved set and the batch; batch insert; write history rows; link entities.
- v3 is "ADD-only": the extraction call no longer issues UPDATE or DELETE, so memories accumulate and nothing is overwritten (README, self-reported as the reason for the benchmark gain). `update()` and `delete()` still exist for explicit calls and write history events.
- So the decision of what to store belongs to an LLM inside the library, run on every `add`. The calling agent only chooses when to call it. Custom instructions can be set per project to steer extraction.
- Dedup is exact-hash plus the LLM seeing near-neighbours; there is no scheduled consolidation. Forgetting: explicit delete or expiry date.

# Storage and retrieval
- Needs an LLM (default an OpenAI model; 24 providers) and an embedding model (default `text-embedding-3-small`; 15 providers), plus a vector store (30 providers: Qdrant, pgvector, Chroma, Pinecone, FAISS and others) and a local SQLite file for history and message buffer. Optional `mem0ai[nlp]` adds spaCy for lemmatising and entity extraction.
- Search (`_search_vector_store`): lemmatise query; extract query entities; embed; over-fetch semantic results (max(4*limit, 60)); keyword/BM25 search if the vector store supports it (sigmoid-normalised, parameters depend on query length); entity boosts (weight 0.5); additive score, threshold default 0.1; optional reranker (Cohere, HuggingFace, LLM, sentence-transformers, ZeroEntropy). Expired memories filtered. `explain=True` returns per-signal score details.
- README benchmark numbers (LoCoMo 92.5, LongMemEval 94.4, BEAM-1M 64.1, ~7K tokens, p50 about 1 s) are self-reported and, per the README, measured on the managed platform with optimisations not in the open-source SDK.

# MCP and other interfaces
- Hosted MCP server, Streamable HTTP, OAuth or `MEM0_API_KEY` bearer. Tools per `docs/platform/mem0-mcp.mdx`: `add_memory`, `search_memories`, `get_memories`, `get_memory`, `update_memory`, `delete_memory`, `delete_all_memories`, `delete_entities`, `list_entities`, `list_events`, `get_event_status`. The server code is not in this repo (hosted).
- `integrations/mem0-agent-plugin/mcp.json` ships a local stdio server (`core/mcp_server.py`) that registers a single tool `search_memories`. Other plugins (Claude Code, Codex, Cursor, OpenCode, Hermes, Kimi, Vercel AI SDK, n8n, Zapier) use hooks or native tools.
- Python `Memory`/`AsyncMemory`, `MemoryClient` (Platform), npm SDK, CLI (`mem0 add`, `mem0 search`; "sign up as an agent" mints an API key without email), FastAPI self-host server (`/memories`, `/search`, `/memories/{id}/history`, `/configure`, ...).

# Isolation, sharing and review
- Scope by `user_id`, `agent_id`, `run_id` (OSS) plus `app_id` and organisation/project on Platform. Filters accept operators. An agent-only scope switches on an extra prompt suffix so agent-generated facts are kept.
- Self-hosted server has API keys and an admin wizard (auth on by default). History per memory ID (`history(memory_id)`) gives an audit trail of ADD/UPDATE/DELETE. No human-review queue in OSS that I found; the Platform has a dashboard.

# Compared with kbnook
It has, kbnook lacks:
- Automatic extraction from raw conversations; the agent need not decide what to write.
- Semantic (embedding) retrieval, entity boosts, optional rerankers and benchmark harness (`evaluation/`, separate memory-benchmarks repo).
- Expiry as a first-class date, user/agent/run scoping filters, per-memory history rows with old/new text.
- Hosted service, 30 vector-store backends, many ready agent plugins.

kbnook has, it lacks:
- Human-readable, git-diffable documents with titles, tags, status, ADRs and a maintained index/log; mem0 memories are one-line rows in a vector store.
- No LLM, embedding model or database in the server; deterministic, explainable BM25F with citations to byte ranges.
- Explicit links and backlinks between notes; in-place find/replace edits with optimistic concurrency; the same operations over MCP and shell.

# Ideas for kbnook
1. Optional `expires`/`valid_until` date in note frontmatter that `note_search` hides by default (an `include_expired` flag). kbnook already has `stale_after`, so this is mostly a default-filter change. Cost: small. Touches: no ADR, extends the note model. Pure server logic, no LLM.
2. Move extraction to the caller, as mem0 does it server-side: ship an MCP prompt (or a line in the server instructions) containing a compact "what to capture" extraction rubric (mem0's prompt bans vague assistant remarks, requires self-contained dated sentences, attributes facts to the user). The calling agent runs it and calls `note_write`. LLM work moves to the agent via a prompt. Cost: text only; ten tools unchanged.
3. Show a "possible duplicate" hint on `note_write` by running the existing BM25F search on the new title/body and returning top hits with scores (mem0 does a neighbour lookup before extraction). Cost: one search per write. Touches no ADR (lexical only, ADR 4); the 0-1 score threshold needs tuning. The repo already has a duplicate hint in commit 3b78aac, so this may only need checking against mem0's approach.
4. Per-note change history rows (old/new text, actor) readable through a `note_read` option. kbnook has log.md and versioned blobs; exposing previous versions would give the same audit. Cost: moderate, store already versions blobs. Might need an ADR if it adds a tool.

# Sources
- https://github.com/mem0ai/mem0 (README.md, mem0/AGENTS.md)
- https://github.com/mem0ai/mem0/blob/main/mem0/memory/main.py (add pipeline, `_search_vector_store`, expiry helpers)
- https://github.com/mem0ai/mem0/blob/main/mem0/utils/scoring.py
- https://github.com/mem0ai/mem0/blob/main/mem0/configs/prompts.py (`ADDITIVE_EXTRACTION_PROMPT`)
- https://github.com/mem0ai/mem0/blob/main/docs/platform/mem0-mcp.mdx
- https://github.com/mem0ai/mem0/blob/main/docs/migration/oss-v2-to-v3.mdx
- https://github.com/mem0ai/mem0/blob/main/docs/docs.json (openmemory redirects)
- https://github.com/mem0ai/mem0/blob/main/integrations/mem0-agent-plugin/mcp.json
- https://github.com/mem0ai/mem0/blob/main/server/main.py
- https://api.github.com/repos/mem0ai/mem0 (stars, push date, latest release)
