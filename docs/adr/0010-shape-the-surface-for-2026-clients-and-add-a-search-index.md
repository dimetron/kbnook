---
type: ADR
title: Shape the surface for 2026 clients and add a search index only past a measured threshold
description: We keep the ten tools and lexical search in memory.
tags: [adr]
status: stable
generated: { by: claude-code/opus-5.5, at: 2026-12-24T02:49:16Z }
adr_status: accepted
---

# Context

kbnook was designed against the MCP revision of 2025-06-18 and a survey of memory servers from 2025. Three things have moved since, and two open questions from this repository ask what they mean for kbnook: should the tools be shaped differently for 2026 clients, and should search move to SQLite FTS5.

**What clients and the spec now reward.** Sources: Anthropic, *Writing tools for agents* and *Advanced tool use*; the MCP specification 2026-07-28; Arize, *MCP vs CLI skills*.

- Tool search with deferred loading pays off from about ten tools or 10K tokens of definitions. Below that it adds little. It matches on tool names, descriptions and the server's `instructions`, so specific names and a clear instruction text now decide whether a tool is found at all.
- One to five realistic examples in a tool's description raised accuracy on complex parameters from 72% to 90% in Anthropic's measurement.
- Results should carry typed `structuredContent` that matches an `outputSchema`, with a text copy. Errors should be results that say what to do next. Tools should be listed in a fixed order so prompt caches hit. A result may carry `resource_link` items. kbnook does all of this except resource links.
- The 2026-07-28 revision makes the protocol stateless. There is no `initialize` handshake and no `Mcp-Session-Id`, and any state between calls travels as explicit arguments. Sampling, roots and logging are deprecated. Elicitation became multi-round-trip results. Tasks moved to an extension. Skills became a final extension (`io.modelcontextprotocol/skills`). The pinned go-sdk v1.9.1 already speaks 2026-07-28.
- Agents with a shell increasingly use a CLI and a short skill in place of MCP tool definitions. In Arize's controlled evaluation the two were equally correct, and the CLI was cheaper on compound tasks. Their advice is to offer both. kbnook already does ([ADR 8](/adr/0008-offer-every-tool-as-a-shell-command-too.md)), and `cmd/kbnook/parity_test.go` now checks that every command's `--json` equals its tool's result.

**What memory servers search with.** basic-memory keeps markdown as the source of truth with a SQLite index beside it, and searches full text plus vectors, with optional reranking. Mem0 is vector-first. Graphiti keeps a temporal graph. Anthropic's memory tool is plain files with no search at all. On LongMemEval-S retrieval, one vendor-run benchmark (agentmemory) measures R@5 at 86% for BM25 alone and 95% for BM25 plus vectors. The gap is widest on paraphrased and preference queries. No independent study measures BM25 with an agent that rephrases its query, which is how kbnook is used.

**What kbnook's search costs, measured on an Apple M2 Max.** The notebook is 1000 notes of 300 words (`BenchmarkSearch`).

| | Before the word cache | With the word cache |
|---|---|---|
| warm search (server) | 43 ms, 70 MB allocated | 15 ms, 4.2 MB |
| cold search (one shell command) | — | 72 ms, 94 MB |

Splitting every note into words on every query was most of the cost. The word split is now kept with each cached note and made once per version. Half of the remaining warm time is listing the store, which is how edits made outside the server are seen.

**SQLite FTS5, checked.** `modernc.org/sqlite` v1.64.0 is pure Go. It builds with `CGO_ENABLED=0` and runs FTS5 with the `porter` and `trigram` tokenizers, `bm25()` with column weights, and `snippet()`. It would add about 7 MB to a 16 MB binary. That figure is estimated from a probe program, not measured on kbnook.

# Decision

We keep the ten tools and lexical search in memory. We polish the surface for 2026 clients, and add a SQLite FTS5 index only when a measured threshold is crossed.

**Options considered.**

| Option | For | Against |
|---|---|---|
| A. Polish the surface: resources, examples, instructions, skill | No new tool and no dependency. Every item targets how 2026 clients find and call tools. | Reverses ADR 5's omission of resources. A few hundred more tokens of descriptions. |
| B1. In-memory BM25F with the word cache (today) | No index to keep consistent. Identical on a laptop and S3. Ranking is held by `TestSearchRanking`. 15 ms warm, 72 ms cold at 1000 notes. | Linear in notebook size. Each shell command loads the whole notebook. Whole-word matching only. |
| B2. SQLite FTS5 as a rebuildable cache, via `modernc.org/sqlite` | Sublinear queries. Shell commands stop loading every note. The trigram tokenizer gives substring matching ("kube" finds "kubernetes"), and `porter` gives better stemming. | A large dependency (about +7 MB). A second copy of the data, which is a cache-invalidation problem on S3 with several replicas. Identifier splitting, the coverage rule, the 0–1 score, the backlink boost and `matched_terms` stay in Go on top. Contradicts "no database" in `AGENTS.md` and "no index files" in ADR 4. |
| B3. Hybrid BM25 + vectors (sqlite-vec, embeddings) | About 9 points of recall in the one benchmark available, mostly on paraphrase. | Needs an embedding model: a network or large local dependency. An index lifecycle. Breaks offline, single-binary use. Evidence is vendor-run. |
| C. Merge or multiply tools; code-mode-only API | — | Ten tools is below the point where deferral helps. The tools are already workflow-sized. Code mode is served by the CLI's `--json`. |

**Decision.**

1. **Surface polish (A), built in this order:**
   1. The capture policy of [ADR 9](/adr/0009-close-five-gaps-found-by-comparing-kbnook-with-kbdb.md) item 1, in the server `instructions` that tool search reads.
   2. One or two realistic examples in the descriptions of `note_search`, `note_edit` and `note_write`.
   3. Notes as read-only MCP resources at `kbnook://{notebook}/{+id}` (the `+` keeps the slashes of an ID), with a `resource_link` on every search hit and write result. A client can then attach a note without a tool call. This is the one change to ADR 5: resources are no longer left out.
   4. A memory-protocol skill served through the Skills extension once Claude Code supports it, saying the same thing for the tools and for the commands.
2. **Search stays B1.** FTS5 (B2) is adopted by a later ADR when either of these holds on a real notebook, measured with `BenchmarkSearch` at that size:
   - warm search exceeds 50 ms, or
   - a cold shell search exceeds 500 ms. By the linear trend that is about 7000 notes of this size.

   When adopted, the index is a cache under the data directory, keyed by note version and rebuilt from the bundle on mismatch. It is never written to S3, and the bundle stays the only source of truth.
3. **Vectors (B3) and tool consolidation (C) are not taken.** Revisit B3 only with a retrieval evaluation on real kbnook notebooks showing that lexical search with rephrasing misses what an agent needed.
4. **Spec 2026-07-28.** kbnook already keeps no state between calls. The session's own notebook comes from the HTTP path (`/mcp/<notebook>`) or the `--notebook` flag, not from a protocol session, so the stateless revision needs no change in design. It is verified with the `mcp-verify` skill when the SDK default moves to it. Sampling, roots and elicitation stay unused.

# Consequences

- Resources make a second way to read a note. A resource's text is the body `note_read` returns by default: the first 32000 bytes, then a marker that points at `note_read` with an offset for the rest. A resource has no offset argument, so the bound matters most for `log`, which grows with every write. `TestNotesAreResources` and `TestResourceBodyIsBounded` hold it to that. A read never creates a notebook, and a missing note, a missing notebook and an invalid ID each give the protocol's "resource not found" error (code -32602, the URI as data) with a reason after it that says which part is wrong and what to call, as the tool errors do. A URI the template does not match is refused by the SDK with its plain message.
- Examples and the capture policy lengthen tool descriptions by a few hundred tokens. That stays far below the threshold where clients defer tools.
- `BenchmarkSearch` (warm and cold) is now the yardstick for the FTS5 threshold. A change that slows search should be judged by it as well as by `TestSearchRanking`.
- The word cache keeps each searched note's words in memory, roughly ten times the size of its body (each word is a token of about 56 bytes plus its folded strings), kept until the server stops. A server holding very large notebooks will use more memory. That is the trade for a 3× faster and 16× leaner warm search.
- Substring matching ("kube" for "kubernetes") stays missing until FTS5 or trigrams are adopted. The `note_search` description keeps telling the model so.
- Research inputs are of mixed strength. The Anthropic posts and the MCP specification are primary sources. The retrieval numbers come from a vendor-run benchmark, and the CLI-versus-MCP evidence is one evaluation on one model. This ADR should be revisited when better evidence appears.

**Progress (2026-12-24).** Decision items 1.1 to 1.3 are built: the capture policy (`TestCapturePolicyIsQuoted`), examples in the `note_write`, `note_edit` and `note_search` descriptions, and notes as resources with resource links (`TestNotesAreResources`). Item 1.4, the skill, waits for client support of the Skills extension. Item 2's word cache is built and measured by `BenchmarkSearch`.
