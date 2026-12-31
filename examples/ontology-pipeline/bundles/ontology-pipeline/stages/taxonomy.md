---
type: Concept
title: Taxonomy
description: "Stage 3: concepts arranged from broad to narrow, where every child passes the is-a test."
tags: [hierarchy, stage]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# Taxonomy

A single hierarchy of concepts, broad to narrow. A plain spreadsheet is enough to start: preferred labels, parent-child links, definitions and [alternative labels](/practices/alternative-labels.md). A standard encoding comes later (pp. 81-139).

## The is-a test

Every child must be a kind of its parent. "Budgeting is a kind of financial literacy" passes. A wheel is a part of a car, not a kind of car, so it fails (pp. 103, 122). Things that are connected without being kinds of each other belong in a [thesaurus](/stages/thesaurus.md).

## Coverage model

Before arranging anything, collect how the domain really talks: use cases, documents, existing vocabularies and industry standards, with one record per source. The coverage model shows where depth is needed, where synonyms are needed, and what is missing. A vocabulary made only from internal sources inherits the organisation's blind spots (pp. 91-100).

## What it does for retrieval

A question is first resolved to a concept through its labels, then documents under that concept or its narrower ones are returned (pp. 130-131). Resolving the label is the first step, and nothing after it works without it.
