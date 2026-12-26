---
type: Reference
title: "LangMem: LangGraph memory tools, background memory manager and prompt optimizer"
description: "A Python library of memory primitives for LangGraph where the agent calls manage/search tools or a background LLM manager extracts and consolidates semantic, episodic and procedural memories into a key-value store; kbnook has no LLM or embeddings in the server."
tags: [agent-memory, langgraph, llm-extraction, python, research, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repo: https://github.com/langchain-ai/langmem, MIT, Python (>=3.10). Maintainer: LangChain. Checked 2026-12-26: about 1.8k stars; `pyproject.toml` version 0.0.30; last push 2026-12-14 (commit fe6d15e); no GitHub releases listed by the API. Development is slow and the package is pre-1.0.
- A library, not a server: you import functions that build tools or runnables, and storage is whatever LangGraph `BaseStore` you configure (in-memory, `AsyncPostgresStore`, or LangGraph Platform's store). It also contains prompt optimisers (procedural memory as updated system prompts) and short-term message summarisation.
- No MCP server in this repo (grep for "mcp" in `src` and README found nothing).

# Memory model
- Three types, from `docs/docs/concepts/conceptual_guide.md`: semantic (facts; stored as a "profile", one updated document, or a "collection", many records), episodic (past experiences, summaries, few-shot examples; collection) and procedural (behaviour rules; stored as prompt rules or collection, evolved by prompt optimisers).
- Unit: a store item `(namespace, key) -> value`. Value is a string or a Pydantic-schema dict; schemas are optional and let you type memories. The store manager keeps "a versioned history of all changes" per its docstring.
- Namespace is a tuple with runtime placeholders, e.g. `("memories", "{langgraph_user_id}")`; this is the only scoping and sharing mechanism.
- The docs say recall should combine similarity with importance and strength (recency/frequency), but I did not verify that the library implements those weights; retrieval is the underlying store's search.
- No links or graph in the core memory API. `graph_rag.py` and `graphs/` exist; I did not examine them.

# Write path
Three routes, which the docs call hot path and background:
1. Hot path: `create_manage_memory_tool(namespace)` returns a tool `manage_memory(content, id, action=create|update|delete)`. Its default instructions tell the model to call it when it sees a new user preference, an explicit "remember this", important working context, or an incorrect/outdated memory. `actions_permitted` can drop delete. `create_search_memory_tool` returns `search_memory(query, limit, offset, filter)`. Here the agent decides, like kbnook.
2. Extraction: `create_memory_manager(model, schemas, instructions, enable_inserts, enable_deletes)` takes a conversation plus current memories and returns inserts/updates/deletions (uses the `trustcall` library for structured patches). `create_thread_extractor` summarises a thread (episodic).
3. Background: `create_memory_store_manager(...)` searches the store for related memories (optionally with a separate `query_model`), runs the manager, and writes back to the store, with phases. `ReflectionExecutor` debounces it: `submit(payload, after_seconds=...)` runs locally in a thread/queue or remotely through the LangGraph client, and a later submit for the same thread supersedes the pending one.
- Consolidation, dedup and forgetting are LLM decisions (insert vs update vs delete); deletes are off by default in the store manager (`enable_deletes=False`).

# Storage and retrieval
- Any LangGraph `BaseStore`; semantic search needs the store configured with an embedding index (README example: 1536 dims, `openai:text-embedding-3-small`). Metadata filters via `filter`. Needs an LLM (README examples use Anthropic or OpenAI keys). No BM25 in LangMem itself; the Postgres store's behaviour is outside this repo.
- Prompt optimisation: `create_prompt_optimizer` and `create_multi_prompt_optimizer` (metaprompt, gradient and prompt-memory strategies) rewrite system prompts from conversation trajectories and feedback.

# MCP and other interfaces
- Python API only: the two tool factories above, `create_memory_manager`, `create_memory_searcher`, `create_memory_store_manager`, `create_thread_extractor`, `create_prompt_optimizer`, `ReflectionExecutor`. Tools are LangChain `StructuredTool`s usable in any LangGraph agent; wrapping them in MCP is left to the user.
- Tool names default to `manage_memory` and `search_memory` (parameter `name`).

# Isolation, sharing and review
- Namespace templates per user, team or assistant; sharing means giving agents the same namespace. No auth layer in the library (relies on the LangGraph platform). Version history is described for the store manager; no human review step.

# Compared with kbnook
It has, kbnook lacks:
- A background reflection pass with debounce, run in a separate process or server.
- Typed memory schemas (Pydantic), profile-vs-collection patterns, and prompt optimisation as procedural memory.
- Semantic search through the store's embedding index.
- Direct fit into LangGraph platform deployments.
kbnook has, it lacks:
- A standalone MCP and CLI server any agent runtime can use, not only LangGraph.
- Human-readable markdown with titles, tags, links and backlinks; ADRs; server-maintained index and log.
- Optimistic concurrency on a directory or S3 store; deterministic lexical search with citations.

# Ideas for kbnook
1. Default instruction text for the capture policy modelled on `manage_memory`'s four triggers (new preference, explicit remember request, important working context, outdated memory). kbnook's server instructions already list similar items; compare wording and add the "existing memory is wrong: update or delete it" trigger if missing. Cost: text. No ADR.
2. Debounced background consolidation without an LLM in the server: a CLI command (`kbnook notebook check`) or MCP prompt that lists candidate duplicates and stale notes (using BM25F similarity and `stale_after`) for the calling agent to merge. LangMem's idea is "a separate pass reviews recent memories"; here the server only finds candidates and the agent does the judgement. Cost: moderate; reuses search. Might need one new read-only tool or an extension to `notebook_list`, which touches the ten-tool decision (ADR 5).
3. `actions_permitted`-style restriction for shared notebooks: a notebook-level setting that disables `note_delete` for some agents. Cost: small config/auth hook; relevant for team notebooks; touches ADR 5 not at all, but needs an authorization story (kbnook has none beyond notebook naming).
4. Namespace templating is not needed: kbnook notebook names already cover per-user/team scoping.

# Sources
- https://github.com/langchain-ai/langmem (README.md, pyproject.toml)
- https://github.com/langchain-ai/langmem/blob/main/src/langmem/__init__.py
- https://github.com/langchain-ai/langmem/blob/main/src/langmem/knowledge/tools.py
- https://github.com/langchain-ai/langmem/blob/main/src/langmem/knowledge/extraction.py (signatures and docstrings)
- https://github.com/langchain-ai/langmem/blob/main/src/langmem/reflection.py
- https://github.com/langchain-ai/langmem/blob/main/docs/docs/concepts/conceptual_guide.md
- https://api.github.com/repos/langchain-ai/langmem (stars, push date; release list empty)
