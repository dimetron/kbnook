---
type: Concept
title: Ontology
description: "Stage 5: classes, properties and constraints formal enough for a machine to reason over."
tags: [owl, stage]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# Ontology

A formal model of a domain: the kinds of things there are, how they may relate, and what follows from that. Where a [thesaurus](/stages/thesaurus.md) says what things are called, an ontology lets a reasoner derive facts and detect contradictions (pp. 171-252).

## Method

1. Fix the scope with [competency questions](/practices/competency-questions.md).
2. Build in three boxes, in this order (pp. 199-200): the CBox holds governance, namespaces and vocabularies; the TBox holds classes, then properties, then constraints; the ABox holds test instances that exercise all of it before release.
3. Write the label and definition before the axioms. If a definition will not come, the concept is not understood yet (p. 198).

## Traps

- Domain and range are not validation. They make the reasoner *infer* a type, so a mistake turns into a wrong fact instead of an error (pp. 196-197).
- The open world: a missing fact is unknown, not false (p. 197).
- Add a constraint only when breaking it would be a real logical error (pp. 197-198).

## Next

Populated with real data it becomes part of a [knowledge graph](/stages/knowledge-graph.md).
