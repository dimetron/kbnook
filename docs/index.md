---
okf_version: "0.2"
---

# kbnook

* [kbnook architecture](architecture.md) - How kbnook is put together: packages, data layout, request flow and limits.

# adr

* [Record architecture decisions as OKF concepts](adr/0001-record-architecture-decisions-as-okf-concepts.md) - We record each architecture decision as a numbered ADR in `docs/adr/`, in exactly the form the `adr_create` tool writes: an OKF concept of `type: ADR` with `# Context`, `# Decision` and `#…
* [A notebook is an OKF bundle and a note is an OKF concept](adr/0002-a-notebook-is-an-okf-bundle-and-a-note-is-an-okf-concept.md) - We store every notebook as one OKF v0.2 bundle and every note as one concept document.
* [Store notebooks as versioned blobs on a filesystem or S3 without a database](adr/0003-store-notebooks-as-versioned-blobs-on-a-filesystem-or-s3.md) - The domain reaches persistence through one four-method interface, `notebook.Store`: `Get`, `Put` with a precondition, `Delete` and `List` by prefix, over a flat key space of versioned blobs.
* [Search lexically in memory without embeddings](adr/0004-search-lexically-in-memory-without-embeddings.md) - `note_search` is lexical.
* [Keep the MCP surface to ten tools](adr/0005-keep-the-mcp-surface-to-ten-tools.md) - The server exposes ten tools, named `noun_verb`:
* [Give each agent its own notebook as its memory](adr/0006-give-each-agent-its-own-notebook-as-its-memory.md) - Every MCP session has a default notebook, and every tool uses it when the `notebook` argument is omitted.
* [Expose the link graph and define no ontology](adr/0007-expose-the-link-graph-and-define-no-ontology.md) - We expose the graph formed by the links between notes and define no ontology.
* [Offer every tool as a shell command too](adr/0008-offer-every-tool-as-a-shell-command-too.md) - The `kbnook` binary is also a command line: each MCP tool has one command that calls the same `notebook.Service` operation.
* [Close five gaps found by comparing kbnook with kbdb](adr/0009-close-five-gaps-found-by-comparing-kbnook-with-kbdb.md) - We close five of these gaps, in this order, adding no MCP tool and no dependency.
