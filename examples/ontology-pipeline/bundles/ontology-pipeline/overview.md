---
type: Reference
title: The Ontology Pipeline in one page
description: "What the book argues, its six stages in order, and where to read on in this notebook."
tags: [book]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# The Ontology Pipeline in one page

Notes on Jessica Talisman, *Ontology Pipeline: A Framework for Knowledge Engineering* (Technics Publications, 2026). They paraphrase the book; page numbers refer to the printed pages. The book itself is not included.

## The argument

Teams reach for an ontology or a knowledge graph first and fail, because the words underneath are not settled. The book borrows the order librarians work in: agree on the terms, then describe, arrange, relate, formalise and populate them. Each stage cleans the material the next one needs, and is useful even if you stop there (pp. 7-18).

| Stage | What it adds | Note |
|---|---|---|
| 1 | One agreed, defined term per concept | [Controlled vocabulary](/stages/controlled-vocabulary.md) |
| 2 | Fields that describe things, and their allowed values | [Metadata schema](/stages/metadata-schema.md) |
| 3 | A broad-to-narrow hierarchy | [Taxonomy](/stages/taxonomy.md) |
| 4 | Synonyms and "see also" relations | [Thesaurus](/stages/thesaurus.md) |
| 5 | Classes, properties and rules a machine can reason with | [Ontology](/stages/ontology.md) |
| 6 | Real instances on top of all of it | [Knowledge graph](/stages/knowledge-graph.md) |

## The practices that run through every stage

- [Competency questions](/practices/competency-questions.md) decide the scope and say when you are done.
- [Alternative labels](/practices/alternative-labels.md) let people find a concept by their own word for it.
- [Definitions and scope notes](/practices/definitions-and-scope-notes.md) draw the boundary of a concept.
- [Homographs](/practices/homographs.md) are one word for two concepts, and are split.
- [Term provenance](/practices/term-provenance.md) records where a term came from.
- [Vocabulary validation](/practices/vocabulary-validation.md) checks all of this by machine.
- [Semantic debt](/practices/semantic-debt.md) is what builds up when nobody maintains it.

## For kbnook

[What kbnook takes from the book](/kbnook/what-kbnook-takes.md) maps each idea to a feature, or says why it was left out.
