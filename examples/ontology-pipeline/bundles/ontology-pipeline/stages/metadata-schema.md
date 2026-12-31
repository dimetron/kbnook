---
type: Concept
title: Metadata schema
description: "Stage 2: the fields that describe a thing, their allowed values, and the application profile that ties schemas together."
tags: [metadata, stage]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# Metadata schema

The set of fields used to describe data and documents, with what each field means and which values it accepts. The [controlled vocabulary](/stages/controlled-vocabulary.md) supplies the values. Fields fall into three groups: structural (how to process it), descriptive (what it is about) and administrative (who owns it, when it was made, how it is kept) (pp. 10-12).

## Metadata application profile

Real organisations have several schemas that will not merge. The book's answer is an application profile: a document that picks elements from existing schemas, says how they are used here, and maps between them (pp. 71-76). It has three layers:

- **Canonical**: what a concept such as "customer" essentially is.
- **Implementation**: how each system records it, with differences documented instead of fought.
- **Translation**: crosswalks that carry the meaning from one schema to another.

Each field says its encoding, whether it is required, and how often it may occur. "A date" is not a definition; "ISO 8601, UTC, the time the order was placed" is.

## Next

[Taxonomy](/stages/taxonomy.md). For recording the origin of values see [term provenance](/practices/term-provenance.md).
