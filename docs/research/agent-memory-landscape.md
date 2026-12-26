---
type: Reference
title: "Agent memory landscape: nineteen projects compared with kbnook"
description: "Overview of open-source agent memory systems as of December 2026, grouped into four families, with the ideas that recur across them and how each fits kbnook's design rules."
tags: [agent-memory, comparison, overview, research]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Purpose

This note is the entry point to `research/`. Each project below has its own note with its memory model, write path, storage, MCP surface and a comparison with kbnook. The notes were written on 2026-12-26 from each project's repository, mostly from code. Star counts come from the GitHub API on that day. Benchmark figures quoted in the notes are self-reported unless a note says otherwise.

# The four families

1. **File-based memory the agent writes.** Markdown or plain files are the source of truth, an agent writes them through explicit tools, and search is lexical. This is kbnook's family: [okf-agent-memory](/research/okf-agent-memory.md), [basic-memory](/research/basic-memory.md), [agent-memory (xChuCx)](/research/xchucx-agent-memory.md), [git-mem](/research/git-mem.md), [engram](/research/engram.md), and now [Letta](/research/letta.md), whose current harness keeps memory as git-tracked markdown with index files.
2. **Memory an LLM extracts.** The service receives messages, and an LLM distils them into facts, entities or observations, stored in vector and graph databases: [mem0](/research/mem0.md), [Graphiti/Zep](/research/graphiti.md), [Hindsight](/research/hindsight.md), [cognee](/research/cognee.md), [MemOS](/research/memos.md), [LangMem](/research/langmem.md), [A-MEM](/research/a-mem.md).
3. **Session capture for coding agents.** Lifecycle hooks record what the agent did, an observer compresses it, and the next session starts with an index: [claude-mem](/research/claude-mem.md), [agentmemory](/research/agentmemory.md).
4. **Structured or framework memory.** Typed records or framework interfaces, not notes: [X-Ray](/research/x-ray.md) (typed memory cells, Kubernetes), [beads](/research/beads.md) (issues and dependencies in Dolt), [ADK-Go memory.Service and adk-go-memory](/research/adk-go-memory.md), and the [MCP reference memory server](/research/mcp-reference-memory.md) (entities, relations and observations in JSONL).

# Comparison

| Project | Lang | Licence | Stars | Unit of memory | Who writes | Retrieval | Needs LLM or embeddings | MCP |
|---|---|---|---|---|---|---|---|---|
| **kbnook** | Go | — | — | note (OKF concept) | agent, explicit | BM25F in memory | no | 10 tools + resource |
| okf-agent-memory | Go | MIT | ~0.9k | OKF concept | agent, explicit | BM25 in memory | no | 7 tools, stdio |
| basic-memory | Python | AGPL-3.0 | ~5.1k | markdown note + typed observations/relations | agent or human | SQLite FTS + vectors, rerank | embeddings optional | yes, many tools |
| agent-memory (xChuCx) | Go | Apache-2.0 | ~15 | markdown section | agent proposes, human reviews | SQLite FTS5 | no | 3 tools |
| git-mem | Go | MIT | 3 | JSON value per key | agent, explicit | substring | no | 9 tools |
| engram | Go | MIT | ~8.7k | observation with topic key | agent, explicit | SQLite FTS5 bm25 | no | 27 tools |
| Letta (letta-code) | TypeScript | Apache-2.0 | ~4.1k (letta: 25.8k) | markdown memory file | the agent itself, plus a reflection agent | index files, grep | LLM | client only |
| mem0 | Python | Apache-2.0 | ~71k | extracted fact | LLM extraction | vectors + BM25 + entity boost | both | hosted |
| Graphiti | Python | Apache-2.0 | ~33.9k | entity, fact edge with validity window, episode | LLM extraction | semantic + BM25 + graph | both, plus graph DB | 13 tools |
| Hindsight | Python | MIT | ~76.4k | fact → observation → mental model | LLM extraction and consolidation | 4 strategies, RRF, rerank, token budget | both, plus Postgres | 40+ tools |
| cognee | Python | Apache-2.0 | ~34.2k | graph entities + chunks | LLM extraction | graph + vector | both | 13 tools |
| MemOS | Python | Apache-2.0 | ~12.7k | MemCube memories | LLM extraction, scheduler | hybrid, Neo4j + Qdrant | both | 16 tools |
| LangMem | Python | MIT | ~1.8k | memory item in a LangGraph store | agent tool or background LLM | store's vector search | both | none |
| A-MEM | Python | MIT | ~1.2k | Zettelkasten note with links | LLM links and rewrites neighbours | Chroma vectors | both | none |
| claude-mem | TypeScript | Apache-2.0 | ~124k | session observation | hook + LLM observer | FTS + local embeddings | LLM, local model | ~35 tools |
| agentmemory | TypeScript | Apache-2.0 | ~31.1k | observation, consolidated in 4 tiers | hooks + consolidation | BM25 + vector + graph, RRF | embeddings optional | 54 + 14 tools |
| X-Ray | Go | Apache-2.0 | 14 | MemoryCell (kind, confidence, typed links) | agent, explicit | keyword + HNSW | embeddings optional | 12 memory tools, HTTP + OAuth |
| beads | Go | MIT | ~29.9k | issue with typed dependencies | agent, explicit | structured queries | no | Python wrapper |
| ADK-Go memory / adk-go-memory | Go | Apache-2.0 / MPL-2.0 | ~9.1k / 0 | session-derived memory | framework / LLM extraction | keyword, FTS5, sqlite-vec | adk-go-memory: both, CGO | none |
| MCP reference memory | TypeScript | MIT → Apache-2.0 | (monorepo) | entity, relation, observation | agent, explicit | substring | no | 9 tools |

# What the landscape says about kbnook's choices

- **Files as the source of truth are gaining ground.** Letta moved from a database-backed server to git-tracked markdown with index files. basic-memory, okf-agent-memory and xChuCx all keep markdown authoritative and treat any database as a rebuildable index. kbnook's OKF bundles are in the same place.
- **No LLM in the server is the minority position, and the cheaper one.** Seven of the nineteen need an LLM to store anything; most of the rest need an embedding model to search well. The file-based Go projects (okf-agent-memory, engram, xChuCx, git-mem) are the only ones that run, like kbnook, as one binary without a model. engram does it on pure-Go SQLite with FTS5, which is the fallback ADR 10 already measured.
- **Typed graphs are common, but they come with an extractor.** Graphiti, cognee, MemOS, X-Ray, basic-memory and the MCP reference server all have typed relations. In each, an LLM or a fixed schema fills them. A-MEM's links are untyped like kbnook's, and its value is in which notes get linked, not in edge types. Nothing found here argues against ADR 7.
- **What kbnook has that almost none of them do:**
  - conditional writes on a directory or S3, so several processes can share a notebook safely;
  - one notebook per agent plus named shared notebooks;
  - ADRs as first-class notes;
  - citations with byte ranges;
  - a capture policy in the server instructions;
  - every tool also available as a shell command.

  okf-agent-memory comes closest, but it has none of the concurrency or S3 parts.

# Ideas that recur

Ranked by how many projects show the idea and how well it fits kbnook's rules: no database, no LLM in the server, CGO=0, ten tools, untyped links.

| # | Idea | Seen in | Fit and cost |
|---|---|---|---|
| 1 | **Secret redaction on write**: strip `<private>…</private>` spans; reject or flag token and key patterns, with an error that tells the agent what to remove | claude-mem, agentmemory, Hindsight, xChuCx | Fits fully. A small deterministic check in `internal/notebook`; matters more once notebooks are shared on S3. |
| 2 | **Supersession beyond ADRs**: a `superseded`/`refuted` status or `valid_until` that search hides by default, and forwarding from a superseded hit to its replacement | Graphiti, mem0, X-Ray, okf-agent-memory, engram | Fits. Metadata and a default filter; links stay untyped. Generalises what ADRs already do. |
| 3 | **Caller-side reflection and consolidation**: an MCP prompt or skill that tells the agent what to keep at session end and how to merge duplicates (corrections > preferences > facts; absolute dates; change nothing if nothing survives) | Letta, cognee, Hindsight, mem0, LangMem, Graphiti | Fits, because the LLM work stays in the agent. This is ADR 10's deferred item 1.4; MCP prompts are available today. |
| 4 | **A notebook check**: broken links, orphans, overdue `stale_after`, missing descriptions, likely duplicates by BM25F similarity | okf-agent-memory, LangMem, X-Ray, A-MEM | Fits as a CLI command first, with no new tool. Could gate CI on `docs/`. |
| 5 | **Token budget on search and read**: `max_tokens` in place of or beside `limit`, reporting what was left out | agentmemory, Hindsight, xChuCx | Fits the bounded-output rule. Approximate tokens as bytes/4. |
| 6 | **Session-start priming**: pinned notes, or a compact index, loaded at session start by a client hook or by the server instructions | beads, claude-mem, Letta, okf-agent-memory | Mostly fits. A `pinned` tag plus a CLI command (`kbnook note list --pinned`) for client hooks; nothing in the server. |
| 7 | **Related notes on write**: return the top lexical neighbours as link candidates, as structured fields | A-MEM, mem0, engram, agentmemory | Fits. kbnook already hints at duplicates; this widens the hint and encourages linking. |
| 8 | **History and conflicts**: read an earlier version of a note; on a version conflict, return the current note so the agent can merge without another read | git-mem, mem0, MemOS | Fits if the store keeps old versions (S3 versioning; FS needs work). Returning the current note on conflict is cheap. |
| 9 | **Notes governing a file**: `code_refs` frontmatter and a path filter on search, so a coding agent finds the decisions about a file before editing it | okf-agent-memory | Fits; one field and one search argument. Valuable for coding agents. |
| 10 | **Human and agent trust**: `verified_by` set by a human; refuse an agent overwrite of a human note without a flag; optional review mode for shared notebooks | okf-agent-memory, X-Ray, xChuCx | Fits; small rules on the write path. A full review mode is a larger change and would need an ADR. |
| 11 | **Size caps and read-only mode**: per-notebook limits on notes or bytes, and a `--read-only` server flag | MCP reference, Letta, beads, basic-memory | Fits; configuration only. |

Rejected, consistently with the ADRs: LLM extraction or an observer inside the server, typed relation records, background schedulers, code mode through an embedded interpreter, and tool tiers (unneeded at ten tools).

# Suggested next steps

Ideas 1, 2 and 4 are small and fit every ADR, so they could be built without a new ADR, or recorded together in one. Idea 3 is the open part of ADR 10 and can start as an MCP prompt now. Ideas 8 and 10 change what the store or the write path guarantees and should each get an ADR first.

# Notes on method

- Three research agents wrote these notes in parallel from shallow clones, read but not run. No benchmark was reproduced.
- Corrections found while researching:
  - `egdev6/engram` is a fork of `Gentleman-Programming/engram`.
  - `vectorize-io/hindsight` now redirects to `hindsightai/hindsight`.
  - `steveyegge/beads` redirects to `gastownhall/beads`.
  - claude-mem dropped Chroma in 17.5.0.
  - X-Ray abandoned CoALA typing (its ADR-035).
  - `letta-ai/letta` is now a landing page; the code is in `letta-ai/letta-code`.
- The local checkout `tmp/xray-memory` is three months behind upstream. `tmp/okf-agent-memory` matches upstream.
