---
type: Concept
title: Knowledge graph
description: "Stage 6: vocabulary, ontology and instance data composed into one queryable architecture."
tags: [graph, stage]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# Knowledge graph

An architecture, not a product: a vocabulary, an [ontology](/stages/ontology.md) and a knowledge base, plus optional parts such as a reasoner, validation and federation. Loading data into a graph database does not make one (pp. 253-256).

## Three patterns

| Pattern | Commits to | Gives up |
|---|---|---|
| Enterprise | breadth across systems | depth and formality |
| Domain | precision, agreed standards | speed of delivery |
| Linked data | openness and links outward | control and performance |

(Comparison on p. 296.)

## Phases

1. **Proof of concept**: 3 to 5 [competency questions](/practices/competency-questions.md) answered correctly on real data, not samples (pp. 307-308).
2. **Pilot**: 10 to 20 questions and real users, who find errors that reviews miss (pp. 308-309).
3. **Production**: a running service with an owner, or [semantic debt](/practices/semantic-debt.md) starts to grow (p. 309).

Any class or relation that no question needs is a candidate to leave out (p. 298).
