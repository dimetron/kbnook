---
type: Concept
title: Semantic debt
description: The silent gap that grows between a vocabulary or model and the domain it describes. What happens when nobody maintains it.
tags: [governance, practice]
generated: { by: claude-code/opus-5.6, at: 2026-12-31T01:03:13Z }
---

# Semantic debt

What accrues when the vocabulary, model or validation falls behind the domain. Unlike technical debt it does not break anything: queries still return results, only subtly wrong ones, and only someone who knows both the domain and the model notices (pp. 315-316).

The remedy is ordinary maintenance: a budget, an owner, and reviews as often as the domain changes.

## The feedback loop

Every failed search, unknown entity or uncertain classification is a report that a term or relation is missing. Collect these, and either add the term or record why not (pp. 314-315). The path from such a signal to a change is usually manual and slow, and that delay is the debt.

Related: [vocabulary validation](/practices/vocabulary-validation.md), [competency questions](/practices/competency-questions.md).
