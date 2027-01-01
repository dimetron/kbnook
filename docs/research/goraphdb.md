---
type: Reference
title: "GoraphDB: an embedded graph database in Go, and whether kbnook could use it"
description: "Could kbnook store or query its notes in GoraphDB? Probe results and fit: an embeddable Cypher graph database on bbolt with an MCP memory server; not adopted, because it needs a local file with one process and our links seldom need multi-hop queries."
tags: [agent-memory, go, graph, research, storage]
generated: { by: "agent:claude-code", at: 2027-01-01T15:16:25Z }
stale_after: 2027-06-30T14:30:20Z
---

# Summary
- [GoraphDB](https://goraphdb.com/) (`github.com/mstrYoda/goraphdb`) is a graph database in Go: a library, a server and an MCP server with `remember`, `recall` and `forget`. Nodes and edges with properties live in one bbolt file per shard; a cluster replicates them with Raft.
- Read at commit `e1de590` (2027-01-01). Apache-2.0, about 115 stars, one author, first commit in February 2026, no tagged release, about 54,000 lines of Go in the root package (tests included).
- **Could we use it? Technically yes, but not as kbnook's storage, and today not as a cache either.** It solves multi-hop questions, which our notebooks rarely ask, and it cannot run on S3, where kbnook's replicas share their data.

# What we tried
A program of ours (not in the repository) loaded notebooks as `(:Note)-[:LINKS]->(:Note)` through the Go library, on one laptop.

| Measured | Result |
|---|---|
| builds with `CGO_ENABLED=0`, also for Windows | yes |
| added to a stripped binary | about 4.3 MB (kbnook is 16.0 MB) |
| load 1,905 notes and 7,234 links | 49 ms, 5.6 MB on disk |
| reopen | 2.5 ms |
| notes linked to both of two categories | 0.8 ms |
| authors with a book and a course on Python (four hops) | 0.4 ms |
| shortest path between two notes | 0.2 ms |
| a second open of the same file (here from the same process) | waits without limit by default; `LockTimeout` makes it fail |
| text search, note in the first five | 249 of 259 questions |
| kbnook's search, the same questions | 254 of 259 |

The questions are those of our search evaluation on `ai-engineering`, `ontology-pipeline` and `thoughtworks-radar`. GoraphDB got each file as one text, so its BM25 had no title or description to weigh; it is not a judgement of its search at its best. It has no word forms ("run" does not find "running") and no text index, by its own documentation. We did not test its vectors, its cluster or its behaviour after a crash.

# Against our decisions
| Decision | Fit |
|---|---|
| Notebooks are files a person can read and edit ([ADR 2](/adr/0002-a-notebook-is-an-okf-bundle-and-a-note-is-an-okf-concept.md)) | No: a binary file becomes the truth, or a second copy that has to be kept in step. |
| Versioned blobs on a directory or S3 ([ADR 3](/adr/0003-store-notebooks-as-versioned-blobs-on-a-filesystem-or-s3.md)) | No: bbolt needs a local file, one process at a time. A server and a shell command on one notebook would block each other. Its answer is its own server or a Raft cluster, which is a service to run. |
| Lexical search in memory ([ADR 4](/adr/0004-search-lexically-in-memory-without-embeddings.md)) | No gain: it reads every text as well, and found slightly fewer notes. |
| Ten tools ([ADR 5](/adr/0005-keep-the-mcp-surface-to-ten-tools.md)) | Cypher would be an eleventh, with a language to get right. |
| Untyped links, no ontology ([ADR 7](/adr/0007-expose-the-link-graph-and-define-no-ontology.md)) | Its strength is typed relations with properties. We have none to store. |

Its dependencies include Raft and gRPC, and it has no release to pin.

# When to look again
Our answer to "what links to X" is a backlink, and to "what links to X and to Y" two calls of `note_list` with `linked_to`. Look again if a question set of a real notebook contains questions over **three links or more** that agents get wrong or answer only after many reads.

Even then the first step is smaller: every link of a notebook is already in memory for the backlinks, so a walk over them needs no dependency. Only if that walk is too slow or a query language is asked for would GoraphDB come in, as a **local index that can be deleted and rebuilt** from the files, never as the source.

For a project that wants typed relations, one machine and no files to edit, GoraphDB itself is a reasonable choice, next to kbnook rather than inside it.


The other graph databases and Cypher packages for Go, and how each would go with S3, are compared in the notebook `go-graph-databases` in the private repository `kbnook-examples`. It comes to the same result for kbnook.
