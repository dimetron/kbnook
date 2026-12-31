---
type: Reference
title: What kbnook takes from the book
description: "Which ideas of the book kbnook adopted, which it measured and left out, and why."
tags: [decision, kbnook]
generated: { by: claude-code/opus-5.6, at: 2026-12-31T01:03:13Z }
---

# What kbnook takes from the book

The decisions and their measurements are ADR 11 and ADR 13 in kbnook's `docs/adr/`. The short version: the book's *method* helped more than its *structures*.

## Adopted

| Book | kbnook |
|---|---|
| [Competency questions](/practices/competency-questions.md) as acceptance tests of a notebook | `kbnook notebook eval`: asks a list of questions and reports those that miss their note |
| The same, as acceptance tests of search | `task eval`: 530 questions over five notebooks, which search changes must pass |
| A failed lookup is a signal ([the feedback loop](/practices/semantic-debt.md)) | `note_search` returns `weak: true` when its best hit may only share a word with the query |
| Building in stages, from the questions up | the `ontology-pipeline` skill in `.agents/skills/` |

## What asking the questions uncovered

Four of the notebook's [own questions](/kbnook/questions.md), asked as whole sentences, did not return their note. Search dropped notes that held few of the words, even when those were the telling ones. Repairing that brought back two of them, and in the evaluation 134 of 140 questions asked as sentences find their note, from 116. The other two used a word their note did not have, "done" and "maintains"; it is now in the descriptions.

## Already there

| Book | kbnook |
|---|---|
| Preferred label, [definition](/practices/definitions-and-scope-notes.md) | a note's title and `description` |
| Lifecycle | `status`, `stale_after` |
| [Provenance](/practices/term-provenance.md) and versions | `generated`, `log`, revisions |
| "See also" | markdown links and backlinks |
| [Validation](/practices/vocabulary-validation.md) | `kbnook notebook check` |

## Measured and left out

[Alternative labels](/practices/alternative-labels.md) as a field, and widening a query with them. Over 120 queries in the searcher's own words, search answered 110 without them and 111 with them. Notes of a few hundred words mostly contain their own synonyms. One rephrased search did far more: 118.

## Left out by the book's own rule

Broader and narrower, typed relations, OWL and reasoning. What no question needs is not modelled, and no question asked of kbnook so far needs them.
