---
type: ADR
title: Search lexically in memory without embeddings
description: "`note_search` is lexical."
tags: [adr]
status: stable
generated: { by: claude-code/fable-5.2, at: 2026-12-20T22:57:27Z }
adr_status: accepted
---

# Context

Memory is only useful if an agent can find what it stored. The comparable servers split into two groups: file-style tools with no search at all (Anthropic's memory tool) or substring search (Obsidian servers), and vector stores that need an embedding model and an index (mem0, xray-memory).

An embedding model is a network dependency or a large local one, and its index is a second store to keep consistent. The caller of this server is a language model that can rephrase a query and try again.

# Decision

`note_search` is lexical. A query is words and quoted phrases; matching ignores case and finds a term inside a word. A note matches if any term occurs. Notes matching more terms always rank above notes matching fewer; within that, a match in the title weighs most, then tags, ID, description and body, with body repetition capped.

Each hit carries a snippet and the byte range of the match in the body, which `note_read` accepts as an offset. Search covers one notebook per call. The tool description tells the model the search is lexical and to try synonyms.

# Consequences

- No model, no index files and no extra dependency; search works identically on a laptop and in S3.
- Recall depends on shared vocabulary. Descriptions and tags written at `note_write` time are what make notes findable, and the tool descriptions ask for them.
- Cost is linear in the size of a notebook per query. That is acceptable at the scale of ADR 3 and is the second limit to revisit.
- Semantic search can be added later behind the same tool without changing its arguments.

**Later change (2026-12-20).** The matching and ranking rules above were replaced by BM25F over whole, folded words, with a rule that a note must contain most of the query's terms: [ADR 9](/adr/0009-close-five-gaps-found-by-comparing-kbnook-with-kbdb.md), item 4. The rest of this decision stands.
