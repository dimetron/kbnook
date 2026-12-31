---
type: Reference
title: Questions this notebook answers
description: "The notebook's own competency questions, each with the note that must answer it."
tags: [evaluation, kbnook]
generated: { by: claude-code, at: 2026-12-30T22:54:25Z }
---

# Questions this notebook answers

[Competency questions](/practices/competency-questions.md) for the notebook itself. After a change, search for the words in the second column; the note named must be among the first five hits.

| Question | Search for | Answered by |
|---|---|---|
| In what order are the stages built? | pipeline stages in order | [Overview](/overview.md) |
| What makes a vocabulary controlled? | controlled vocabulary | [Controlled vocabulary](/stages/controlled-vocabulary.md) |
| How do several schemas live together? | crosswalk between schemas | [Metadata schema](/stages/metadata-schema.md) |
| Is a wheel a kind of car? | is-a test | [Taxonomy](/stages/taxonomy.md) |
| When is SKOS enough? | SKOS | [Thesaurus](/stages/thesaurus.md) |
| Why is domain and range not validation? | domain and range | [Ontology](/stages/ontology.md) |
| Which phases does a graph project go through? | knowledge graph phases | [Knowledge graph](/stages/knowledge-graph.md) |
| How do I know when the model is done? | acceptance tests for a model | [Competency questions](/practices/competency-questions.md) |
| What do I do with one word that means two things? | one word two concepts | [Homographs](/practices/homographs.md) |
| What happens if nobody maintains it? | model falls behind the domain | [Semantic debt](/practices/semantic-debt.md) |
| What did kbnook adopt, and what not? | kbnook adopted | [What kbnook takes](/kbnook/what-kbnook-takes.md) |

Search for the subject in a few words, not for the sentence. Asked in full, four of these questions miss their note, because "do", "with" and "know" count as terms too.

A wider set, written by someone who did not write the notes, is in `internal/notebook/testdata/eval/ontology-pipeline`.
