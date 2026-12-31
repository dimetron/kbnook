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

# Second round, 2026-12-31

## Rule 3: questions asked as whole sentences

Explored on `docs` and `ai-engineering` with 56 answerable sentences and 24
without an answer (`sentences.json`). Two candidates were frozen before the
sentences for the other three notebooks were opened (84 answerable, 36 not,
written by another author, on another model). Two fragments of those
sentences were seen earlier, while checking which commands their author ran.

- **H**: a note stays in the result when it holds enough of the terms, as
  before, or when it scores at least half of what the best hit scores.
- **J**: H, and English function words in a query are not terms.

Over the three held-out notebooks, "answered" being a wanted note in the
first five hits, adopt H if

1. at least 5 more sentences are answered (net), and
2. no fewer of the short queries of round one are answered (net), and
3. on average at most 3 more hits are returned, and
4. at least 90% of the sentences without an answer are weak.

Adopt J in its place if it meets the same four and, compared with H,
answers at least 3 more sentences or marks at least 10 percentage points
fewer answered sentences weak.

Result: both meet the four conditions, and J is adopted. Sentences answered:
74 before, 83 with H, 84 with J, of 84. Short queries: 173, 175 and 177 of
180. Hits returned for a sentence: 9.0, 4.8 and 3.9. Sentences without an
answer that are weak: 36 of 36 each time. Answered sentences that are weak:
62 of 74, 71 of 83 and 50 of 84, which is 26 points fewer with J than with H.

After this run "done" was taken off J's list of function words. Every count
above stayed the same.
