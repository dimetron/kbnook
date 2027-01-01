---
type: ADR
title: Say when a search is weak and add no alternative labels
description: "We tell the caller when a search result is weak, keep the evaluation as a test that search changes must pass, and add no alternative labels, typed relations or ontology."
tags: [adr]
status: draft
generated: { by: claude-code/opus-5.6, at: 2026-12-30T22:55:20Z }
adr_status: proposed
---

# Context

Jessica Talisman's *Ontology Pipeline* (2026) describes how librarians build knowledge systems in stages: a controlled vocabulary, metadata, a taxonomy, a thesaurus, an ontology, a knowledge graph. Our reading notes are the notebook `ontology-pipeline` in the private repository `kbnook-examples`. We asked which of its ideas would make kbnook better for the agents that use it.

Much of it is here already: a title is a preferred label, `description` a definition, `status` and `stale_after` a lifecycle, `generated` and revisions a provenance record, and links the "see also" relation. Three ideas were not:

1. **Alternative labels.** Record synonyms and acronyms on a concept, resolve the searcher's word to the concept, then retrieve. [ADR 4](/adr/0004-search-lexically-in-memory-without-embeddings.md) named shared vocabulary as the limit of lexical search, so this looked like the obvious gain.
2. **Competency questions.** Write down the questions a knowledge base must answer, and use them as its acceptance test. [ADR 9](/adr/0009-close-five-gaps-found-by-comparing-kbnook-with-kbdb.md) put a retrieval evaluation off, and [ADR 10](/adr/0010-shape-the-surface-for-2026-clients-and-add-a-search-index.md) made one the condition for reconsidering vectors.
3. **The feedback loop.** A search that finds nothing useful should be recognisable as a gap. `note_search` nearly always returns something, because it falls back to notes holding any of the terms, and nothing told the model when that was all it got.

We built the evaluation first and let it decide the other two. It has 330 queries over five notebooks of 16 to 150 notes: in the note's own words, in other words, and with no answer. Separate language-model agents wrote the queries and the alternative names, without seeing each other's work, the ranking code or a result. Each acceptance rule was written down before its confirming run, on notebooks nobody had queried. The data, the rules and their limits are in `internal/notebook/testdata/eval/`; `task eval` prints the numbers.

**Alternative labels made no difference that matters.** "Answered" means that a right note is in the first five hits. Only the queries in other words are shown; those in the note's own words were all answered either way.

| Notebook | Notes given other names | Answered without | Answered with | With one second try, no names |
|---|---|---|---|---|
| docs | 30 of 31 | 12 of 20 | 13 of 20 | 19 of 20 |
| ai-engineering | 34 of 150 | 19 of 20 | 19 of 20 | 19 of 20 |
| thoughtworks-radar (confirming) | 11 of 35 | 79 of 80 | 79 of 80 | 80 of 80 |

- The rule asked for six more answers on the radar notebook. There were none, and only one was left to gain, so that notebook could show that names are not needed there but not how much they would help where search does badly.
- A separate `aliases` field, and names written into the description, gave the same number of answers. Expanding a query with a note's other names across the whole notebook, tried on the first two notebooks, added nothing to the field. The field and the expansion were prototypes and are not in the tree.
- With note bodies cut to 300 bytes, names answered 3 more of 40. Real notes tend to contain their own synonyms: the note on Letta says "MemGPT".
- Names taken from one author's failed searches moved another author's right note to first place in 40 of 40 queries, from 38 (prototype).

**The score already tells an answer from a gap.** Call a result weak when it is empty or its best hit scores below 0.5.

| Weak results | No note answers | Not answered in five hits | Answered |
|---|---|---|---|
| three notebooks explored | 40 of 40 | 6 of 10 | 23 of 160 |
| two notebooks confirming | 39 of 40 | 4 of 5 | 15 of 75 |
| rule, set before confirming | at least 90% | at least half | at most 25% |

Searching a second time only when the first result is weak raises the answered queries from 235 to 244 of 250, for 48 more searches.

# Decision

We tell the caller when a search result is weak, keep the evaluation as a test that search changes must pass, and add no alternative labels, typed relations or ontology.

1. **`note_search` returns `weak: true`** when nothing was found or the best hit scores below 0.5. The tool description says what to do: check the hits, and if they do not answer, search once more in other words before treating the subject as not recorded. `note search` has the same field in `--json` and prints a line to stderr. It is judged on the first page only. The hits and their order do not change.
2. **The evaluation stays in the tree.** `TestEvalWeak` fails when fewer than 90% of the unanswerable queries are weak or more than 25% of the answered ones are. `TestEvalOtherNames` fails when a query in a note's own words is not answered. A change to ranking is judged by both, beside `TestSearchRanking`.
3. **No `aliases` field and no query expansion.** An author who knows that people use another name writes it in the description, which search reads already.
4. **No broader and narrower, typed relations or reasoning.** [ADR 7](/adr/0007-expose-the-link-graph-and-define-no-ontology.md) stands. The book's own rule is to leave out what no question needs, and we have no question that needs them.
5. **A skill, `ontology-pipeline`**, teaches the part that is method and not software: how to build a notebook for a domain, starting from its questions.

# Consequences

- An agent can tell "found" from "only shares a word" without knowing what a score means. We have not measured whether agents act on it. That needs an agent in the loop.
- About one answered query in six is marked weak, and one in three on the smallest notebook. That is why the text says the result *may* not answer. The cost is one more search.
- 0.5 belongs to today's ranking. A change to the score has to be checked with `task eval`, and the threshold moved if needed.
- ADR 10 asked for a retrieval evaluation on real notebooks before reconsidering vectors. This is a first one: lexical search with a second try on weak results answers 244 of 250 queries, which gives no reason to add them.
- The evidence has limits. The queries were written by language models of one family that had read the notes, so people and agents who have not will miss more often. Notebooks have at most 150 notes. Nobody checked the expected answers a second time.
- Look at alternative labels again if a real notebook shows searches that stay weak after rephrasing although the note exists. Names taken from failed searches are the version to try first.
- The evaluation reads the notebooks in `docs/` and in `kbnook-examples`, and skips those that are not checked out. Rewriting them can move its numbers: the figures above are from the confirming run, and two pages of `ontology-pipeline` rewritten and one extended after it changed one answered query to a miss.
