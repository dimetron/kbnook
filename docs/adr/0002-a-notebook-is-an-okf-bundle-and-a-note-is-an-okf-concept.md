---
type: ADR
title: A notebook is an OKF bundle and a note is an OKF concept
description: We store every notebook as one OKF v0.2 bundle and every note as one concept document.
tags: [adr]
status: stable
generated: { by: claude-code/fable-5.2, at: 2026-12-20T18:28:22Z }
adr_status: accepted
---

# Context

Agents need a place to keep knowledge that humans can also read, review and move elsewhere. The comparable servers each invented a store: the MCP reference memory server keeps a JSON knowledge graph, basic-memory keeps markdown plus a SQLite index, mem0 and Letta keep rows in a service.

Google's Open Knowledge Format (OKF v0.2, github.com/GoogleCloudPlatform/knowledge-catalog) specifies the "LLM wiki" pattern as plain files: a bundle is a directory of markdown concept documents with YAML frontmatter, where `type` is the only required key and the file path is the concept's identity. `index.md` and `log.md` are reserved for a table of contents and an update history.

# Decision

We store every notebook as one OKF v0.2 bundle and every note as one concept document. The note ID is the OKF concept ID: the file path without `.md`.

- The server interprets `type`, `title`, `description`, `tags`, `status`, `stale_after` and `generated`. Every other frontmatter key is kept verbatim across rewrites.
- `generated.by` is the MCP client's name and version in OKF's `<producer>/<version>` actor form; `generated.at` is the time of the write.
- The server maintains the bundle's root `index.md` (one section per top-level directory, each entry with the note's description) and `log.md` (dated entries, newest first). Agents read both through `note_read` and cannot write them.
- Frontmatter is parsed by a small line-based reader in `internal/notebook`, not a YAML library, because round-tripping unknown keys byte for byte matters more than interpreting all of YAML.
- A markdown file without frontmatter, as a person might drop into the directory, is read as a note whose body is the whole file.

# Consequences

- A notebook is a directory anyone can `cat`, edit, diff and put in git, and other OKF tools can consume it.
- The server must tolerate files it did not write. It does, and tests cover hand-edited files.
- The frontmatter reader handles the YAML that OKF documents use (plain, quoted and block scalars, flow and block lists) but not anchors or multi-document streams. Unknown keys are unaffected because they are never interpreted.
- A comment line directly under a key the server interprets is dropped when that note is rewritten.
- Index and log upkeep costs two extra store writes on a create or delete and one on an edit. A failure there is logged, not returned: both files are derived and the next change repairs the index.
- The third-party okf-agent-memory project implements an "OKF v0.3" with `superseded_by` and `x-` extension keys. The upstream specification was still 0.2 on 2026-12-20, so kbnook declares `okf_version: "0.2"`.
