---
type: Concept
title: Controlled vocabulary
description: "Stage 1: a finite, governed list with one preferred, defined term per concept."
tags: [stage, vocabulary]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# Controlled vocabulary

A finite list of terms an organisation agrees to use, each one defined and told apart from its neighbours. What makes it *controlled* is the discipline: one preferred label per concept, a rule for synonyms, and a process for adding and retiring terms (pp. 9-10, 19-52).

It is not a glossary for people, nor a data dictionary describing how columns are stored; those point back to it (p. 9). It also does not model the world. Structure comes in later stages (p. 21).

## How to build one

1. Name the decisions it must support, such as search, tagging or routing, and what is out of scope (p. 21).
2. Harvest terms from where the language already lives: tags, titles, column names, tickets, and above all search logs, which show the words people type rather than the ones a team prefers (p. 23).
3. Merge duplicates: choose one preferred term and keep the rest as [alternative labels](/practices/alternative-labels.md) (pp. 28-29).
4. Split [homographs](/practices/homographs.md), and write a [definition](/practices/definitions-and-scope-notes.md) for every term.
5. Pilot it on real work and measure precision and recall before enforcing it (p. 50).

## Next

[Metadata schema](/stages/metadata-schema.md) gives the terms fields to live in; [taxonomy](/stages/taxonomy.md) arranges them.
