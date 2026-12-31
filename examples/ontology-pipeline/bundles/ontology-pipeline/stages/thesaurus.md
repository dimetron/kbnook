---
type: Concept
title: Thesaurus
description: "Stage 4: a taxonomy plus synonyms and associative links, usually encoded in SKOS."
tags: [skos, stage]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# Thesaurus

A [taxonomy](/stages/taxonomy.md) that also records which labels are equivalent and which concepts are related without being parent and child, like "see also" in a book index (pp. 141-169).

SKOS, a small W3C vocabulary, is the usual encoding:

| Relation | SKOS | Meaning |
|---|---|---|
| Equivalence | `prefLabel`, `altLabel`, `hiddenLabel` | names of one concept |
| Hierarchy | `broader`, `narrower` | more general, more specific |
| Association | `related` | connected, neither contains the other |
| Mapping | `exactMatch`, `closeMatch` | the same or a similar concept in another scheme |

## When to stop here

SKOS relations are for browsing, indexing and widening a query. They carry no logic: a narrower concept does not inherit anything (p. 196). The book says that for many organisations this is all the context an AI system needs, and advises trying it early and measuring the output before building something heavier (pp. 152-153).

If the questions need inference, go on to an [ontology](/stages/ontology.md).
