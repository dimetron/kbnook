---
type: ADR
title: Record architecture decisions as OKF concepts
description: "We record each architecture decision as a numbered ADR in `docs/adr/`, in exactly the form the `adr_create` tool writes: an OKF concept of `type: ADR` with `# Context`, `# Decision` and `#…"
tags: [adr]
status: stable
generated: { by: claude-code/fable-5.2, at: 2026-12-20T18:28:22Z }
adr_status: accepted
---

# Context

kbnook needs a durable record of why it is built the way it is, and one of its own features is managing architecture decision records (ADRs) for the agents that use it. Two formats for the project's own decisions would mean two things to maintain.

# Decision

We record each architecture decision as a numbered ADR in `docs/adr/`, in exactly the form the `adr_create` tool writes: an OKF concept of `type: ADR` with `# Context`, `# Decision` and `# Consequences` sections (Michael Nygard's structure).

- The decision state lives in `adr_status`: proposed, accepted, rejected, deprecated or superseded (the MADR set).
- OKF's own `status` is derived from it: proposed is `draft`, accepted is `stable`, everything else is `deprecated`.
- A decision is never rewritten. Reversing it means a new ADR that lists the old one in `supersedes`; the old one gets `superseded_by` and stays readable.
- Files are named `adr/NNNN-slug.md`, numbered in order of creation.

# Consequences

- `docs/` is itself an OKF bundle, written by the server it documents, so the format is exercised by the project.
- `adr_status`, `supersedes` and `superseded_by` are extension keys, which OKF v0.2 allows; another OKF tool will preserve them but not interpret them.
- Numbering is serialised inside one server process. Two servers on one S3 bucket could give two different decisions the same number; they would still be distinct files.
