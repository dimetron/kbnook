---
name: ontology-pipeline
description: Build or repair a kbnook notebook for a whole domain, starting from the questions it must answer. Use when turning documents, a glossary or a codebase's vocabulary into a notebook, when a notebook's searches keep missing notes that exist, or when someone asks for a taxonomy, thesaurus, ontology or knowledge graph.
---

# Ontology pipeline

Build knowledge the way librarians do: settle the words first, add structure only when a question fails without it. The method is from Jessica Talisman's *Ontology Pipeline*. For the commands themselves, run `kbnook help`.

**Competency questions** steer every step: questions the finished notebook must answer, each with the note that answers it.

## Steps

1. **Write the competency questions.** Collect 10 to 20 from the people or agents who will ask. Each has a definite answer: "Which service owns refunds?" qualifies, "understand billing" does not. Most will be lookups; include one that needs two notes and one that asks for a whole set. Keep them in a `questions.json` beside the bundle, in the asker's words, and add a few the notebook should *not* answer, which mark its scope:

   ```json
   [{"query": "Which service owns refunds?", "want": ["services/billing"]},
    {"query": "payroll run", "want": []}]
   ```
   Done when every question has an owner who agrees it matters.

2. **Harvest the terms.** Take them from where the language is used: headings, identifiers, tags, tickets, and searches that failed. Record the source of each.
   Done when every noun in the questions is on the list.

3. **Settle one note per concept.**
   - Two words for one thing: one note, titled with the spelled-out name people use most.
   - One word for two things: two notes, each titled so that it is clear alone (`Customer account`, `Customer prospect`).
   - `description` is the definition: what kind of thing it is, and what sets it apart from its neighbours. If it will not come, the concept is not understood yet; go back to the source.
   Done when every harvested term is a note, another name for one, or listed as out of scope.

4. **Give each note a kind**, its `type`. Begin with the kinds every notebook shares: `Concept` (what is it), `Playbook` (how to do it), `Reference` (facts to look up), `Source` (where it comes from), `Example`. Add one of your own only if someone will ask for all of its notes, or they need something the others lack; define it as a case of a shared kind ("a `Prediction` is a Reference with a deadline"). A subject is not a kind, and neither is a state such as *draft*.
   Done when no note is left with the default type `Note`, and all kinds are equally general.

5. **Arrange and link.** Group by ID prefix, one level to start. Put a child under a parent only if *every* child is a kind of the parent; if only some are, link them instead. Every other relation is a markdown link in a sentence that says what it means: "Refunds are approved by [finance](/teams/finance.md)".
   Done when `note_read` shows at least one link or backlink on every note.

6. **Write the overview**, the note `overview` with the type `Overview`: the notebook's description of its own design. Put in it what a search cannot find, and nothing else:
   - what the notebook is about, where it comes from, and what is left out;
   - where to start, for the two or three things people come for, and the exact `note_list` call for each set someone may ask for;
   - a table of the kinds: what each is, and in which directories, in backquotes (`` `Prediction` ``, `` `predictions/` ``);
   - words with a special sense *here*, above all pairs that are easily confused. Not a glossary: a term has its note.

   Keep it to a page. Do not list the notes; the index does, and the server writes that.
   Done when `kbnook notebook check` reports no problems. For an overview of this type it also reports kinds and directories left out, and notes that cannot be reached from it.

7. **Ask every question.** Run `kbnook notebook eval questions.json`. It prints the questions whose note is not in the first five hits, and those that should find nothing but did. For each failure, find the cause and fix that:

   | What you see | Cause | Fix |
   |---|---|---|
   | no note covers it | a gap | write the note, or move the question out of scope (`"want": []`) |
   | the note exists, and other words find it | the searcher's word is missing | add that word to the note's `description` |
   | several notes compete | unclear boundaries | sharpen the descriptions, or merge the notes |
   | the note is found but does not answer | the content is thin | go back to the source |

   Without a shell, run `note_search` for each question and look at the first five hits, and read through `note_list` in place of the check.

   Done when the command exits zero, or every question that still fails is recorded as a known gap.

8. **Hand it over.** Set `stale_after` on facts that expire, name who keeps the notebook, and run steps 6 and 7 in CI or after every large change.

## When someone asks for an ontology

Find the question that fails today and build the lowest stage that answers it.

| The question needs | Build |
|---|---|
| the right document for a word | notes with good descriptions (steps 1 to 7) |
| everything of one kind | a `type`, ID prefix or tag, read with `note_list`; say so in the overview |
| what is here, and what is not | the overview |
| what is connected to X | links, read as backlinks or with `note_list` `linked_to` |
| facts derived from rules, or contradictions detected | an ontology with a reasoner, outside kbnook, which has no typed relations (ADR 7) |

## What we measured

From ADR 11, 13 and 14: over 530 questions on five notebooks, and three trials with agents. It decides where effort goes.

- **Rephrasing beats curating synonyms.** Notes of a few hundred words mostly contain their own synonyms: listing other names up front answered 1 more query in 120, and one rephrased search answered 8 more. Add a name when a search has failed for want of it. Very short notes gain a little more.
- **Search for the subject, not the sentence.** Both find the note, but half of the answered sentences are marked weak, against about one in six short queries.
- **`weak: true` means check, then rephrase once.** It marked 139 of 140 questions that had no answer.
- **Agents miss members of a set, not single facts.** All seven incomplete answers in two trials were to "which ones ..." questions. A search shows the best five; a list is complete.
- **An overview does not save reading.** Agents told to begin with one did no better than with the index. Write it so that people and agents know what the notebook is and a command can check it, and keep it short.
- **Have someone else write the test questions.** The author of a note searches in the note's own words, and those always work.
