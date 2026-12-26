---
type: Reference
title: "Graphiti (and Zep): temporal knowledge graph built from episodes by an LLM"
description: "A Python framework that has an LLM turn ingested episodes into entities and time-bounded fact edges in a graph database, whereas kbnook stores untyped markdown notes with no graph records, LLM or database."
tags: [agent-memory, graph, llm-extraction, mcp, python, research, temporal]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Repo: https://github.com/getzep/graphiti, Apache-2.0, Python (>=3.11). Maintainer: Zep AI. Checked 2026-12-26: about 33.9k stars; v1.0.1 released 2026-12-17; last push 2026-12-25 (commit 6a2a9da). Core package `graphiti-core` 1.0.1; reference MCP server `mcp_server` 2.0.0.
- Graphiti builds and queries "temporal context graphs": entities (nodes), facts (edges with validity windows) and episodes (the raw inputs they came from). You supply the graph database (Neo4j, FalkorDB, Amazon Neptune or Relate), the LLM and the embedder.
- Zep (product, getzep.com) is the managed, enterprise service built on Graphiti, with its own graph store (Konig, per the README), users/threads, dashboard and SDKs. Not open source; I did not evaluate it beyond the README comparison table. Paper: arXiv 2501.13956 ("Zep: A Temporal Knowledge Graph Architecture"); not read in full here.

# Memory model
- Episode: a message, text blob or JSON given to `add_episode`, stored as an episodic node (the provenance layer).
- Entity node: name, LLM-written `summary`, `name_embedding`, labels, `attributes`.
- Entity edge ("fact"): `name` (relation), natural-language `fact`, `fact_embedding`, `episodes` (source episode IDs), and four timestamps: `valid_at`, `invalid_at` (when the fact was true in the world), `created_at`, `expired_at` (when the system learned/retired it), plus `reference_time`. This is the bi-temporal model.
- Facts are never deleted by contradiction: a newer fact marks the old edge `invalid_at`/`expired_at`.
- Ontology: optional developer-defined entity and edge types as Pydantic models ("prescribed"), or learned. Optional communities (cluster summaries, built by `build_communities`) and "sagas" (ordered episode sequences with summaries).
- No confidence score; provenance is edge to episode IDs.

# Write path
- LLM extraction runs on every episode: extract entities, dedupe against existing nodes, extract edges, resolve edges against existing ones (`resolve_extracted_edges`), detect contradictions and set invalidation times, update node summaries, embed names and facts. Node dedup uses exact normalisation, MinHash/LSH fuzzy matching (`dedup_helpers.py`) and LLM judgement. Temporal bounds from the LLM are normalised in code (`temporal_edge_utils.py` has regexes for future-tense assertions and deadlines).
- Who decides: the LLM inside Graphiti. The calling agent only submits episodes (optionally `custom_extraction_instructions`, `excluded_entity_types`, `reference_time`). `add_episode` processing is slow and rate-limit prone; the README tells users to keep concurrency low for LLM 429s.
- Forgetting: explicit delete of an episode or edge; otherwise old facts are retained as history.

# Storage and retrieval
- Graph DB (Neo4j >= 5.26 is a base dependency; FalkorDB, Neptune and Relate via extras) plus an embedding model and an LLM; optional cross-encoder rerankers (OpenAI, Gemini, BGE).
- Hybrid search configured per scope (edges, nodes, episodes, communities): methods `bm25`, `cosine_similarity`, `breadth_first_search`; rerankers `rrf`, `mmr`, `node_distance` (distance from a centre node), `episode_mentions`, `cross_encoder` (`search_config.py`). Recipes in `search_config_recipes.py`. Filters on valid/invalid dates, edge types, entity types.
- Retrieval does not need an LLM call at query time (README claim; sub-second is self-reported, not measured here). Only ingestion is LLM-heavy.

# MCP and other interfaces
- Reference MCP server (`mcp_server/src/graphiti_mcp_server.py`), HTTP at `/mcp/` by default, stdio optional; Docker with FalkorDB (default) or Neo4j. Tools: `add_memory`, `search_nodes`, `search_memory_facts`, `get_entity_edge`, `get_episodes`, `get_episode_entities`, `delete_entity_edge`, `delete_episode`, `add_triplet`, `build_communities`, `summarize_saga`, `clear_graph`, `get_status`. `add_memory` returns immediately and processes in a per-`group_id` sequential queue.
- Also a FastAPI reference REST service (`server/`) and the Python library. README warns that both reference servers have no authentication, authorisation or prompt-injection protection and are not production deployments.

# Isolation, sharing and review
- Partition by `group_id` (required on search tools); any caller can touch any group on the reference servers. Production auth and tenancy are left to the integrator or to Zep.
- History is intrinsic: invalidated facts stay queryable "as of" a date, and every fact links to source episodes. No human review step; a viewer is part of Zep's dashboard, not the OSS repo.

# Compared with kbnook
It has, kbnook lacks:
- Typed entities and relations, with optional Pydantic ontology and graph traversal (BFS, node-distance rerank).
- Bi-temporal validity of facts and automatic invalidation of contradicted facts.
- Embedding and cross-encoder retrieval; automatic extraction from unstructured data and JSON; episode-level provenance for every derived fact.
kbnook has, it lacks:
- No LLM, embedder or graph DB in the server; one static binary; works on a directory or S3.
- Human-readable notes, ADR workflow, index/log, optimistic concurrency, auth-free local use without prompt-injection exposure to a server-side LLM.
- Backlink-boosted lexical search with byte-range citations; same operations as CLI commands.

# Ideas for kbnook
1. Validity window in frontmatter (`valid_from`, `valid_until`) plus `supersedes`/`superseded_by` links on ordinary notes, with search hiding superseded notes by default. kbnook ADRs already have supersession; this generalises it to notes. Cost: modest; no LLM, no DB. Touches ADR 7 only mildly (still untyped links, but one reserved frontmatter key). Better to reuse the existing `stale_after` and `deprecated` status first.
2. "Provenance by link": convention that a derived note links to the raw note(s) it was distilled from (Graphiti's fact→episode). Needs only prompt text plus the existing backlink display. Cost: text; no ADR. The agent does the LLM work.
3. Caller-side contradiction check: instruct agents in the capture policy to `note_search` the claim, and when a hit disagrees to fix it in place or mark it deprecated with a link to the replacement, instead of appending. LLM work stays in the agent. Cost: text. kbnook's "fix notes in place" rule already points that way.
4. Do not copy: typed edges and entity records conflict with ADR 7; the value comes from an LLM extractor that kbnook deliberately excludes.

# Sources
- https://github.com/getzep/graphiti (README.md, pyproject.toml)
- https://github.com/getzep/graphiti/blob/main/graphiti_core/edges.py, nodes.py
- https://github.com/getzep/graphiti/blob/main/graphiti_core/search/search_config.py
- https://github.com/getzep/graphiti/blob/main/graphiti_core/utils/maintenance/edge_operations.py, dedup_helpers.py, temporal_edge_utils.py
- https://github.com/getzep/graphiti/blob/main/mcp_server/src/graphiti_mcp_server.py and mcp_server/README.md
- https://api.github.com/repos/getzep/graphiti (stars, release, push date)
- arXiv 2501.13956 cited via README (paper not read).
