---
name: ontology-pipeline
description: Build or repair a kbnook notebook for a whole domain, starting from the questions it must answer. Use when turning documents, a glossary or a codebase's vocabulary into a notebook, when a notebook's searches keep missing notes that exist, or when someone asks for a taxonomy, thesaurus, ontology or knowledge graph.
---

# Ontology pipeline

Build knowledge the way librarians do: settle the words first, add structure only when a question fails without it. The method is from Jessica Talisman's *Ontology Pipeline*; notes on the book are the notebook in `examples/ontology-pipeline`. For the commands themselves, run `kbnook help`.

**Competency questions** steer every step: questions the finished notebook must answer, each with the note that answers it.

## Steps

1. **Write the competency questions.** Collect 10 to 20 from the people or agents who will ask. Each has a definite answer: "Which service owns refunds?" qualifies, "understand billing" does not. Store them in a note `questions`, as a table of question, the 2 to 4 words someone would search for, and the answering note.
   Done when every question has an owner who agrees it matters, and what is out of scope is written below the table.

2. **Harvest the terms.** Take them from where the language is used: headings, identifiers, tags, tickets, and searches that failed. Record the source of each.
   Done when every noun in the questions is on the list.

3. **Settle one note per concept.**
   - Two words for one thing: one note, titled with the spelled-out name people use most.
   - One word for two things: two notes, each titled so that it is clear alone (`Customer account`, `Customer prospect`).
   - `description` is the definition: what kind of thing it is, and what sets it apart from its neighbours. If it will not come, the concept is not understood yet; go back to the source.
   Done when every harvested term is a note, another name for one, or listed as out of scope.

4. **Arrange and link.** Group by ID prefix, one level to start. Put a child under a parent only if it *is a kind of* the parent. Every other relation is a markdown link in a sentence that says what it means: "Refunds are approved by [finance](/teams/finance.md)".
   Done when `note_read` shows at least one link or backlink on every note.

5. **Check the form.** Run `kbnook notebook check`.
   Done when it reports no problems.

6. **Ask every question.** Search for the words in the table with `note_search`. A question passes when its note is in the first five hits. For each failure, find the cause and fix that:

   | What you see | Cause | Fix |
   |---|---|---|
   | `weak: true`, and no note covers it | a gap | write the note, or move the question out of scope |
   | the note exists, and other words find it | the searcher's word is missing | add that word to the note's `description` |
   | several notes compete | unclear boundaries | sharpen the descriptions, or merge the notes |
   | the note is found but does not answer | the content is thin | go back to the source |

   Done when every question passes, or is recorded as a known gap.

7. **Hand it over.** Set `stale_after` on facts that expire, and say in `questions` who keeps the notebook and that step 6 is repeated after every large change.

## When someone asks for an ontology

Find the question that fails today and build the lowest stage that answers it.

| The question needs | Build |
|---|---|
| the right document for a word | notes with good descriptions (steps 1 to 6) |
| everything of one kind | an ID prefix, `type` or tag, read with `note_list` |
| what is connected to X | links, read as backlinks or with `note_list` `linked_to` |
| facts derived from rules, or contradictions detected | an ontology with a reasoner, outside kbnook, which has no typed relations (ADR 7) |

## What we measured

From ADR 11, over 330 queries on five notebooks. It decides where effort goes.

- **Rephrasing beats curating synonyms.** Notes of a few hundred words mostly contain their own synonyms: listing other names up front answered 1 more query in 120, and one rephrased search answered 8 more. Add a name when a search has failed for want of it. Very short notes gain a little more.
- **Search for the subject, not the sentence.** "one word two concepts" finds its note; "What do I do with one word that means two things?" does not.
- **`weak: true` means check, then rephrase once.** It marked 79 of 80 queries that had no answer, and also about one in six that had one.
- **Have someone else write the test questions.** The author of a note searches in the note's own words, and those always work.
