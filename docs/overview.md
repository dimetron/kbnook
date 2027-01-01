---
type: Overview
title: kbnook documentation
description: "What kbnook's own documentation holds: the architecture, the decisions behind it, and the projects it was compared with"
tags: [docs]
generated: { by: "agent:claude-code", at: 2027-01-01T14:32:06Z }
---

# kbnook documentation

How kbnook is built and why, for those who change it. It is itself a kbnook notebook. How to install and use the server is in the repository's `README.md`, and the rules for working on the code are in `AGENTS.md`.

# Where to start

- **How it works now:** [architecture](/architecture.md). It is kept up to date with the code.
- **Why it is so:** the decision records, from [the first](/adr/0001-record-architecture-decisions-as-okf-concepts.md) on. The ones that shape everything else are [notebooks are OKF bundles](/adr/0002-a-notebook-is-an-okf-bundle-and-a-note-is-an-okf-concept.md), [blobs, not a database](/adr/0003-store-notebooks-as-versioned-blobs-on-a-filesystem-or-s3.md), [lexical search](/adr/0004-search-lexically-in-memory-without-embeddings.md) and [no ontology](/adr/0007-expose-the-link-graph-and-define-no-ontology.md).
- **How it compares:** [the landscape of agent memory](/research/agent-memory-landscape.md), which links a note on each project.

# Kinds of note

| Kind | What it is | Where |
|---|---|---|
| `ADR` | one decision, its reasons and its consequences; corrected by a new one that supersedes it, not by editing | `adr/` |
| `Reference` | the architecture, which describes the present | the root |
| `Reference` | what another project does, as read on the date in the note; each expires | `research/` |

# Words with a special sense

- **Notebook**, **note**, **index**, **log**, **link**: as defined in `AGENTS.md`, one word for each thing.
- **Proposed** and **accepted** (`adr_status`): whether the maintainer has agreed to a decision. Code may already follow a proposed one.
- **Overview** and **index**: this page is written by hand; the index is made by the server.

# What is left out

Plans and open work, the command reference (`kbnook help`), and the evaluation data, which is beside the tests in `internal/notebook/testdata/eval`.
