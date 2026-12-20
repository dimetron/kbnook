---
type: ADR
title: Expose the link graph and define no ontology
description: We expose the graph formed by the links between notes and define no ontology.
tags: [adr]
status: stable
generated: { by: claude-code/fable-5.2, at: 2026-12-20T19:47:02Z }
adr_status: accepted
---

# Context

Agents asked of a memory not only "which notes mention X" but "what is around X": what depends on a service, what a decision affected, what else a person owns. Lexical search ([ADR 4](/adr/0004-search-lexically-in-memory-without-embeddings.md)) cannot answer these, because the related note need not share words with the question.

Two designs were considered. The first is an ontology with typed entities and relations, as in the MCP reference memory server or cognee. It needs its own tools for entities and relations (nine in the reference server), a schema to enforce, and in practice an LLM to extract the graph from prose. The second is the graph the notes already form: OKF concepts link to each other with ordinary markdown links, and the specification deliberately leaves those links untyped and `type` values unregistered, with the meaning of a relationship carried by the surrounding prose.

[ADR 5](/adr/0005-keep-the-mcp-surface-to-ten-tools.md) left link and backlink queries out until a need showed up.

# Decision

We expose the graph formed by the links between notes and define no ontology.

- A note's links are the markdown links in its body that resolve to a note ID in the same notebook: targets starting with `/` are relative to the bundle root, others to the note's directory. Links inside code, to external URLs, to non-notes and to the index or log are not edges. An ADR's `supersedes` and `superseded_by` are edges too.
- `note_read` returns `links` (with `missing: true` where the target does not exist) and `backlinks`, each with titles and capped at 50, plus totals.
- `note_list` takes `linked_to` and returns every note that links to the given one, paged like any listing.
- Links are extracted when a note is parsed and kept with the cached note, so the graph costs no storage and no extra reads beyond what search already does.
- There are no typed relations, no entity records and no new tools. The surface stays at ten tools; this amends the list of omissions in ADR 5.

# Consequences

- An agent can walk from a note to its neighbours and find what refers to a decision, with no schema to learn.
- Notebooks remain plain OKF v0.2: another OKF tool sees the same graph from the same links.
- A link's meaning is whatever the prose says. Queries such as "everything that depends on X, transitively" are several calls made by the agent, not one made by the server.
- `note_read` now loads the notebook's listing to compute backlinks: one extra store listing per read on S3.
- Missing targets are reported, not rejected, as OKF requires; they are how an agent sees knowledge that is referred to but not yet written.
- If typed relations become necessary, the compatible route is an extension key in frontmatter (for example `relations`) and an optional schema note, recorded in a new ADR.
