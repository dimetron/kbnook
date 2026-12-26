---
type: ADR
title: Keep the MCP surface to ten tools
description: "The server exposes ten tools, named `noun_verb`:"
tags: [adr]
status: stable
generated: { by: claude-code/opus-5.5, at: 2026-12-24T02:49:16Z }
adr_status: accepted
---

# Context

Every tool costs context in each session of every agent, and tools that overlap make a model choose badly. A survey of comparable servers shows the common core: read a page, write a page, edit part of a page, list, search, delete, and pick a namespace. It also shows surface that grows without clear use: the reference memory server needs nine tools for entity, relation and observation bookkeeping; basic-memory adds schema, move and context tools.

Anthropic's memory tool shows what models handle well: exact-match `str_replace` that fails on zero or several matches, and truncated reads with a way to continue.

# Decision

The server exposes ten tools, named `noun_verb`:

- `notebook_list`, `notebook_create`
- `note_write` (create or replace; omitted fields keep their value), `note_read` (also serves `index` and `log`), `note_edit` (replace exact text, or append when `old_text` is omitted), `note_list`, `note_search`, `note_delete`
- `adr_create` (numbers the record and handles supersession), `adr_update` (status only)

Every list and search tool takes `limit` and `cursor`. `note_read` cuts long bodies with a marker and `next_offset`. Tool failures are results written for the model: what was wrong and what to call next.

Deliberately left out, to add only when a real need shows up: rename or move (write the new note, delete the old), notebook deletion, cross-notebook search, link and backlink queries, MCP resources and prompts, and source ingestion with citations into sources.

# Consequences

- ADRs get two tools instead of a parallel set: they are notes, so reading, listing and searching them uses the note tools with `type: "ADR"` or the `adr/` prefix.
- Moving a note breaks links to it, since there is no rename.
- `AGENTS.md` describes Sources and Citations as part of the domain. They are not implemented; OKF's `sources` frontmatter is preserved on notes, and a search hit's byte range is the only citation the server produces today.
- Adding a tool later is compatible; removing one is not, which is the reason to start small.

**Later change (2026-12-21).** Cross-notebook search is no longer left out: `note_search` takes `notebooks`, and `note_write` returns `similar` when it creates a note ([ADR 9](/adr/0009-close-five-gaps-found-by-comparing-kbnook-with-kbdb.md), item 5). The surface is still ten tools.

**Later change (2026-12-24).** MCP resources are no longer left out: every note is a read-only resource at `kbnook://<notebook>/<id>`, and search and write results link to it ([ADR 10](/adr/0010-shape-the-surface-for-2026-clients-and-add-a-search-index.md)). The surface is still ten tools.
