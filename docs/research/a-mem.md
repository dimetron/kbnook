---
type: Reference
title: "A-MEM: Zettelkasten-style agentic memory with LLM-evolved notes and links"
description: "A research prototype in which each memory is a note with keywords, tags, context and links to neighbour notes, and an LLM decides on each add whether to link them and rewrite their metadata; kbnook has the same note-and-link shape but no LLM, embeddings or automatic linking."
tags: [agent-memory, llm-extraction, python, research, vector, zettelkasten]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Repo: https://github.com/agiresearch/A-mem, MIT, Python. Maintainer: AGI Research (org `agiresearch`; paper authors Xu, Liang, Mei, Gao, Tan, Zhang). Checked 2026-12-26: about 1.2k stars; last push 2025-12-12 (commit ceffb86); no releases. The shallow clone shows one commit, so I could not read history.
- Paper: "A-MEM: Agentic Memory for LLM Agents", arXiv 2502.12110 (submitted 2025-02-17). I read the arXiv abstract page only, not the full paper. The README says this repo is a usable memory system and that paper results are reproduced in a different repo, `WujiangXu/AgenticMemory`.
- Small code base: three modules, about 1.1k lines (`memory_system.py` 727, `retrievers.py` 303, `llm_controller.py` 97). It is a library, with no server, MCP or CLI.

# Memory model
- Unit: `MemoryNote` with `content`, `id` (UUID), `keywords`, `context` (default "General"), `category` (default "Uncategorized"), `tags`, `links` (list of related note IDs), `timestamp` and `last_accessed` (YYYYMMDDHHMM), `retrieval_count`, `evolution_history`.
- Relations: `links` is an untyped list of note IDs, like kbnook's markdown links, but created by an LLM rather than written by the author, and stored in metadata rather than in the text. Search returns linked neighbours alongside direct hits (`search_agentic`, flagged `is_neighbor`).
- The paper's design (per abstract): notes get structured attributes, then links are built from similarities, and new memories can trigger updates to existing memories' context and attributes, "memory evolution".
- No confidence, expiry or provenance fields. `retrieval_count`/`last_accessed` exist as usage statistics; I found no code that uses them for ranking or forgetting.

# Write path
- `add_note(content, **kwargs)` creates the note, then `process_memory`: if other notes exist, find the 5 nearest neighbours by embedding, send note plus neighbours to the LLM with an evolution prompt, and expect JSON: `should_evolve`, `actions` (`strengthen` and/or `update_neighbor`), `suggested_connections`, `tags_to_update`, `new_context_neighborhood`, `new_tags_neighborhood`. `strengthen` appends the suggested connection IDs to the note's `links` and replaces its tags; `update_neighbor` overwrites the context and tags of the neighbour notes. Then the note is added to ChromaDB.
- Every `evo_threshold` (default 100) evolutions the whole Chroma collection is rebuilt from the in-memory dict (`consolidate_memories`).
- Observation at the checked commit: `analyze_content` (LLM extraction of keywords, context, tags) is defined but nothing calls it (grep over `agentic_memory/` and `tests/`), so `add_note` does not auto-generate keywords or context unless the caller supplies them, which differs from the README's "let the system handle context and keyword generation". The `update_neighbor` branch maps neighbour indices to notes through list position of the in-memory dict, which I did not test and is fragile. Treat the code as a prototype.
- Who decides: the LLM on every add; the caller supplies content and optional metadata. Dedup is not handled. Deletion is explicit (`delete`).

# Storage and retrieval
- Notes live in an in-process Python dict (`self.memories`); the vector copy is in ChromaDB with sentence-transformers embeddings (default `all-MiniLM-L6-v2`). The constructor resets the "memories" collection, so persistence across runs is not the default; `PersistentChromaRetriever` and `CopiedChromaRetriever` exist in `retrievers.py` for sharing a persisted collection, and `pickle` is imported in `memory_system.py`, but I did not verify a save/load path.
- LLM backends: OpenAI or Ollama. Search: `search`/`search_agentic(query, k)`: Chroma similarity top-k, then add linked notes (up to k neighbours). No BM25, no rerank, no hybrid.
- Results in the paper (six foundation models, benchmark gains over baselines) are the authors' own claims; I did not check them.

# MCP and other interfaces
- None: Python class `AgenticMemorySystem` with `add_note`, `read`, `update`, `delete`, `search`, `search_agentic`, `find_related_memories`, `consolidate_memories`. No MCP, REST or CLI.

# Isolation, sharing and review
- None built in: one process-wide collection named "memories". No users, namespaces, auth, history beyond the `evolution_history` field, or human review. Note that the LLM rewrites neighbours' context and tags in place, so a bad evolution step silently changes old notes.

# Compared with kbnook
It has, kbnook lacks:
- Automatic link suggestion between a new note and its nearest neighbours.
- Automatic rewriting of related notes' tags and context when new information arrives ("evolution").
- Semantic search and a one-hop neighbour expansion in results.
- Per-note usage counters (retrieval count, last accessed).
kbnook has, it lacks:
- Persistent, human-readable, versioned notes; links live in the note text and are visible to humans and to backlink search.
- No model dependency; an MCP and CLI interface; ADRs; multi-notebook isolation; concurrency control.
- Edits go through explicit `note_edit` calls, so no silent LLM rewrite of other notes.

# Ideas for kbnook
1. Neighbour hints on write, no LLM: after `note_write`, return the top few lexically similar notes (BM25F) as "related notes you could link to", with a one-line reason (shared tags or terms). The calling agent decides whether to add a markdown link. This is A-MEM's link step with the LLM role moved to the caller. Cost: one search per write; fits ADR 4 and 7 (untyped links). The repo's duplicate hint already uses similar machinery.
2. One-hop expansion in search: `note_search` option `expand: true` that appends notes linked from or to each top hit (A-MEM's `is_neighbor`). kbnook already uses backlinks as a ranking boost; this would show them. Cost: small, output must stay bounded (`limit` counts neighbours separately). No new tool.
3. A "link your notes" step in the capture policy or an MCP prompt: when writing a note, search first and link to 1-3 related notes, and when a new fact changes an old note, edit that note in place and say so in the log reason. This is "evolution" by the agent, which keeps humans able to review each change in `log.md`. Cost: text only.
4. Usage counters (last read, read count) in the server log or note metadata to find stale notes. Cost: a write on every read, which conflicts with read-only semantics and optimistic concurrency; probably not worth it. Say "none" unless staleness needs it.

# Sources
- https://github.com/agiresearch/A-mem (README.md)
- https://github.com/agiresearch/A-mem/blob/main/agentic_memory/memory_system.py
- https://github.com/agiresearch/A-mem/blob/main/agentic_memory/retrievers.py
- https://arxiv.org/abs/2502.12110 (abstract page only)
- https://api.github.com/repos/agiresearch/A-mem (stars, push date)
- Not read: the full paper, https://github.com/WujiangXu/AgenticMemory.
