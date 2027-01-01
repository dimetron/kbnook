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

# Third round, 2027-01-01: agents in the loop

The first two rounds ask whether search returns the right note. This one asks
what an agent then does, and starts from a fault seen in an audit: the server
tells an agent to begin with `index`, which is 2 to 26 KB on the small example
notebooks and 305 KB on `courses-and-books`, where a read is cut at 32 KB.

## Rule 4: begin with a layered overview

- **Before**: the notebook as it was, with the start advice as it was: "note_read
  id "index" for the table of contents, or note_search".
- **After**: the same notes, with an `overview` of type `Overview` that says
  what the notebook holds, its kinds of note, where each is and how to go
  deeper, and the advice to begin with it.

Three notebooks of 1905, 150 and 28 notes. Eight questions each, by an author
who was told neither that an overview was being tested nor which arms there
are: three lookups, two collections, one relation, one about the notebook, one
that it cannot answer. Every agent gets the eight questions of one notebook
and the commands `note read`, `note list` and `note search`, and every byte
they print is counted by a wrapper. Two agents for each notebook and arm, so 12
in all. Answers are graded by another agent that sees the key and not the arm.

Change the advice in the server instructions if, over the 96 answers,

1. the "after" agents give at most one correct answer fewer, and
2. they read at least 20% fewer bytes in all, and
3. on no notebook do they read more than 10% more.

"About" questions are what an overview is for, so the count is also given
without them. It is a small trial: it can show a large effect or a harm, and
cannot show that a small difference is real.

**Result: not met, so the advice stays.** Before: 47 correct, 1 partial. After:
45 correct, 3 partial; without the "about" questions 41 and 39 of 42. No answer
was wrong in either. Every partial one was an incomplete set.

| Notebook (notes) | bytes before | bytes after |
|---|---|---|
| courses-and-books (1,905) | 360,642 and 355,573 | 77,281 and 80,294 |
| ai-engineering (150) | 111,052 and 127,092 | 96,103 and 138,354 |
| state-of-llms-2026 (28) | 31,363 and 26,572 | 35,454 and 52,939 |

Condition 1 fails by one answer and condition 3 on the small notebook (+52%).
Condition 2 is met only on paper: the shell command prints the whole 305 KB
index, where `note_read` would stop at 32,000 bytes. With that cut the totals
are 466,238 and 480,425, 3% more. On a small notebook the index is itself the
better map: it gives every ID and its description in a few KB.

## Rule 5: an index that fits one read

Written after rule 4 was answered (see its result) and before this run. The
index stays the place to start. While it is longer than 32,000 bytes, which is
what `note_read` returns at once, its longest directories become one entry
each. A notebook whose index already fits is not changed, so the test needs a
large one, and `courses-and-books` is the only one.

- **Before**: the layered notebook with the index listing all 1,905 notes, cut
  at 32,000 bytes with the marker `note_read` adds.
- **After**: the same notebook with the bounded index (7 KB).

The start advice is the same in both: "note_read id "index" for the table of
contents, or note_search". Eight new questions of the kinds of rule 4, by
another author who knows of no comparison. Three agents for each arm. Same
counting and blind grading.

Keep the bounded index if, over the 48 answers, the "after" agents

1. give at most one correct answer fewer, and
2. read fewer bytes in all.

**Result: not met, so the index stays as it is.** Before: 23 correct, 1 partial.
After: 22 correct, 2 partial, within condition 1. Bytes before: 131,713,
169,629 and 121,068, in all 422,410. After: 132,118, 122,810 and 192,417, in
all 447,345, 6% more. Saving 25 KB on the first read does not show in the
total: agents spent four to seven times that on notes, lists and searches. Three agents
an arm cannot tell 6% from nothing, but the rule asked for a gain and there is
none to see.

## Rule 6: the changed `ontology-pipeline` skill

Written before any notebook was built. The skill gained a step on kinds of note
and one on the overview, and asks for questions that need two notes or a set.

Four agents build a notebook from the same text, the 10,000-word manual of a
graph database, two with the old skill and two with the new one. Another
author, who sees only the manual, writes eight questions of the kinds of rule
4. One reader for each notebook answers them, with bytes counted and answers
graded blind, as before.

Keep the change if

1. the readers of the two new notebooks give, together, at most one correct
   answer fewer of 16, and
2. both new notebooks pass `notebook check` with an overview of type
   `Overview`.

Bytes are reported and not part of the rule: two notebooks an arm differ by
more than the skill would explain.

**Result: met, so the change stays.** 16 of 16 correct with each skill. Both
new notebooks pass the check with their overview. Of the old ones neither has
an overview, and their types are `Playbook` and `Reference` in one, `concept`,
`how-to` and `reference` in the other.

Readers of the new notebooks read more: 55,939 and 56,448 bytes, against 47,238
and 41,426, 27% in all. The questions were too easy to show a difference in
answers, so what the changed skill is known to give is notebooks that are built
alike and say what they are, at a price in reading.
