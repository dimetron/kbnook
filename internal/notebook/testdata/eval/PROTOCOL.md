# Acceptance rules, each written before its confirming run

Both rules were written on 2026-12-30. The first two notebooks, `docs` and
`ai-engineering`, were explored freely. A rule was then tested on notebooks
for which no query existed when it was written.

## Rule 1: aliases on notes. Not met.

Corpus: `thoughtworks-radar`, 35 short notes. Three authors who did not see
each other's work: queries A, queries B, aliases.

Adopt if, over the 80 "other" queries of A and B:

1. at least 6 more queries have an answer in the first five hits (net), and
2. "same" loses no first place, and
3. no "none" query gains a hit scoring 0.5 or more.

Result: 79 of 80 without aliases and 79 of 80 with them. Condition 1 could
not have been met: plain search left one query to gain.

## Rule 2: a result that says it is weak

A search is *weak* when it has no hit or its best hit scores below 0.5. The
0.5 was in the evaluation from the start; what it separates was noticed on
the three notebooks above, so it is tested on two others: `ontology-pipeline`
(written for this change) and `okf-agent-memory` (the notebook another
project keeps about itself).

Adopt if, over both:

1. at least 90% of "none" queries are weak, and
2. at most 25% of the queries answered in the first five hits are weak, and
3. where at least 4 queries are not answered in the first five hits, at
   least half of them are weak.

Result: met. 39 of 40 "none" queries are weak (98%), 15 of 75 answered ones
(20%), and 4 of 5 that were not answered.
