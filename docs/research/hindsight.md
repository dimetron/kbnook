---
type: Reference
title: "Hindsight: retain/recall/reflect agent memory with banks on PostgreSQL"
description: "A server that uses an LLM to extract facts, consolidate them into evidence-backed observations and write standing \"mental models\" or markdown \"pages\", unlike kbnook's agent-written notes with no LLM or database in the server."
tags: [agent-memory, graph, llm-extraction, mcp, python, research, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Canonical repo: **https://github.com/hindsightai/hindsight**. `vectorize-io/hindsight` is the old name: both `https://github.com/vectorize-io/hindsight` and its API URL answer HTTP 301 to `hindsightai/hindsight` (checked 2026-12-26). The README says Vectorize renamed itself Hindsight AI. Some package names and image paths still say `vectorize-io` (npm `@vectorize-io/hindsight-client`, Go module path `github.com/vectorize-io/hindsight/...`).
- MIT licence, Python (API server, `hindsight-api-slim/`) with TypeScript control plane/clients, CLI, Helm chart. About 76.4k stars; latest release v1.4.1 (2026-12-22); last push 2026-12-24 (commit fc7ea87). Maintainer: Hindsight AI, Inc. (formerly Vectorize). Paper: arXiv 2512.12818 (not read here).
- A memory service that tries to make agents "learn, not just remember": raw facts are consolidated into observations, and observations into mental models. Benchmark claims (LongMemEval state of the art, "independently reproduced" by Virginia Tech and The Washington Post) are self-reported in the README.

# Memory model
- Bank: isolated store, "one brain" per user, agent or project. Holds a `mission`, disposition traits (skepticism, literalism, empathy), directives (standing rules, optionally tag-scoped) and templates.
- Fact types: `world` facts, `experience` (the agent's own), `observation` (consolidated belief with evidence quotes and a proof count, refined not overwritten), plus mental models (a stored answer to a defined `source_query`, regenerated on triggers) and pages (mental models arranged in a folder tree, projectable to disk as markdown files with YAML frontmatter).
- Metadata per memory: `context`, `timestamp`, `tags`, free `metadata`, `document_id`; entities, relationships, temporal and causal links extracted by the LLM. Documents and sessions are also stored. Retain can scan for secrets/PII ("Memory Defense", 45 patterns, redact or block).
- Relations: LLM-extracted entity, temporal and causal links form a graph used by recall. Typed internally, not by the caller.

# Write path
- `retain(content, context, timestamp, tags, ...)`: an LLM extracts facts, entities, times and relationships, normalises them to canonical entities and indexes. Retain is async in MCP (`retain` returns, `sync_retain` waits). The agent or an integration decides what to send; the LLM decides what facts it becomes.
- Consolidation runs automatically after retain: each new fact is compared with related observations and either creates, strengthens, weakens or extends one. Optional small "decision models" (`hs-decide-1-flash`, 0.8B) take the easy judgements to cut LLM calls (README says about 40% on its own eval; self-reported).
- Mental models/pages refresh on triggers: after consolidation, cron, or manual `refresh_mental_model`; `delta` mode edits sections rather than regenerating.
- Coding-agent integrations (`npx @vectorize-io/hindsight-coding-agents install ...`) capture transcripts automatically through hooks.

# Storage and retrieval
- PostgreSQL is the primary store (pgvector HNSW by default; pgvectorscale, vchord or scann configurable); Oracle AI Database is an alternative. Docker image bundles an embedded Postgres (`pg0`). Runtime needs an LLM (25+ providers, or local) and an embedding model (default local models; `hs-embed-1`, 384 dims, is offered); a cross-encoder reranker (`hs-rerank-1`).
- `recall` runs four strategies in parallel: semantic vectors, BM25 keyword (five backends, e.g. native tsvector, noted in docs as "TF-IDF, not true BM25"), graph (entity, temporal, causal links) and temporal range filtering; results fused by reciprocal rank fusion, cross-encoder reranked, trimmed to a token budget (`max_tokens`, `budget` low/mid/high). Options: `types`, `tags` with match modes, `query_timestamp`, `temporal_window`, `include_chunks` (source text), `include_entities`, `include_source_facts`.
- Page search is document-level: full text plus semantic, fused, no rerank.
- `reflect` is an agentic LLM loop over memories, observations, mental models and directives; it can return JSON matching a `response_schema`.

# MCP and other interfaces
- Built-in MCP endpoint per bank, on by default: `http://localhost:8888/mcp/{bank_id}/` (Streamable HTTP); bank also via `X-Bank-Id` header; multi-bank mode at `/mcp/` adds `bank_id` params. Optional API-key tenant extension (`Authorization: Bearer`); open by default. A stdio variant `hindsight-local-mcp` exists. `HINDSIGHT_API_MCP_INSTRUCTIONS` appends deployment rules to the `retain`/`recall` tool descriptions; per-bank instructions exist too; tools can be filtered per bank.
- Tool names (from `hindsight-docs/docs/developer/mcp-server.md`): `retain`, `sync_retain`, `recall`, `reflect`, `create_mental_model`, `list_mental_models`, `search_mental_models`, `get_mental_model`, `update_mental_model`, `delete_mental_model`, `refresh_mental_model`, `clear_mental_model`, `list_banks`, `create_bank`, `get_bank`, `get_bank_stats`, `update_bank`, `delete_bank`, `clear_memories`, `list_directives`, `create_directive`, `delete_directive`, `list_memories`, `get_memory`, `list_documents`, `get_document`, `update_document`, `delete_document`, `list_operations`, `get_operation`, `cancel_operation`, `list_tags`, `get_page_tree`, `search_pages`, `get_page`, `create_page_folder`, `create_page`, `update_page_node`, `delete_page_node`, `list_sessions`, `search_sessions`, `get_session`, plus knowledge-bank tools. That is over forty tools; I counted them from the docs headings, not by running the server.
- Also REST API, Python/TypeScript/Go clients, CLI, control-plane UI (port 9999), embedded Python mode, many framework integrations (LangGraph, CrewAI, LlamaIndex, Vercel AI SDK and others).

# Isolation, sharing and review
- Strict per-bank isolation, tenant extension for auth, tags for scoping inside a bank, audit log (`engine/audit.py`, MCP audit logging), document history. Memory Defense for secrets. Pages can be exported as a markdown bundle for review in git; I did not find an approval queue for writes.

# Compared with kbnook
It has, kbnook lacks:
- Automatic extraction, consolidation of facts into evidence-counted beliefs, and regenerated summary pages.
- Four-strategy recall with embeddings, reranker, temporal filters and token budgets.
- Standing directives per bank, tags with boolean match modes, secret/PII scanner on writes, async operations API.
kbnook has, it lacks:
- Zero model dependencies and no Postgres; a single static binary on a directory or S3.
- Notes humans and agents both write, with explicit links, backlinks, ADRs, server-kept log and index, optimistic concurrency.
- A ten-tool surface (Hindsight exposes over forty), and notes as MCP resources.

# Ideas for kbnook
1. Secret/PII guard on `note_write`/`note_edit`: a deterministic regex set (API keys, tokens, private keys) that rejects or redacts with an actionable error. No LLM needed, pure Go. Cost: small; touches no ADR, a new error path. Directly relevant because agents write to shared notebooks.
2. Server-instruction extension from deployment config: an optional `--instructions-file` flag (Hindsight's `HINDSIGHT_API_MCP_INSTRUCTIONS`) so teams add their own capture rules to the tool descriptions. Cost: small; keeps ten tools.
3. Evidence-count convention for consolidated notes: when an agent merges several notes into one, it records the source note links and a "seen N times" line. The consolidation LLM work is done by the calling agent via an MCP prompt ("consolidate notes about X"); the server only offers `note_search` and `note_edit`. Cost: text; no ADR.
4. `recall`-style token budget: `note_search`/`note_read` taking `max_tokens` instead of only `limit`, since agents budget context in tokens. Cost: tokenisation approximation (bytes/4) in Go; fits the "bounded output" rule.

# Sources
- https://github.com/hindsightai/hindsight (README.md; redirect from vectorize-io checked with `curl -I`)
- https://github.com/hindsightai/hindsight/blob/main/hindsight-docs/docs/developer/mcp-server.md
- https://github.com/hindsightai/hindsight/blob/main/hindsight-docs/docs/developer/retrieval.md, observations.mdx, pages.mdx, storage.md
- https://github.com/hindsightai/hindsight/blob/main/hindsight-api-slim/hindsight_api/mcp_tools.py and `_vector_index.py`
- https://github.com/hindsightai/hindsight/blob/main/hindsight-api-slim/README.md
- https://api.github.com/repos/hindsightai/hindsight (stars, release, push date)
- Not read: arXiv 2512.12818, hindsight.ai website.
