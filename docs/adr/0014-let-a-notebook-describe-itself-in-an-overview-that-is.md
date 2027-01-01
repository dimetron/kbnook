---
type: ADR
title: Let a notebook describe itself in an overview that is checked
description: "A notebook describes its own design in the note `overview` with the type `Overview`, and `notebook check` holds it to that."
tags: [adr]
status: draft
generated: { by: "agent:claude-code", at: 2027-01-01T14:35:50Z }
adr_status: proposed
---

# Context

An audit of eight notebooks found the same gaps in most. Four gave every note the type `Note`, so the type told a reader nothing. The one for AI engineering had an `overview` that listed all its notes, over 20 KB, which the index does already. Nothing said what a directory was for, which words had a special sense, or what had been left out, and no command noticed.

The question was how much ontology a notebook needs, and whether showing it in layers, little first, helps. Research on both is in the notebook `knowledge-bases` in the private repository `kbnook-examples`. In short: moderate breadth beats depth for people, graphs and formal ontologies help in some studies and not in others, and descriptions of a repository did not help coding agents in the one controlled study we found.

So we tried it before deciding, with rules written down first (rules 4 and 5 in `internal/notebook/testdata/eval/PROTOCOL.md`), on agents that answer questions through kbnook, with bytes counted and answers graded blind:

- **Begin with a layered overview instead of the index.** 45 of 48 correct, against 47; 3% more bytes, and 52% more on the smallest notebook.
- **Shorten the index to fit one `note_read`**, by collapsing large directories. 22 of 24 correct, against 23; 6% more bytes.

A graph database was considered too: GoraphDB, tried on our largest notebook ([research](/research/goraphdb.md)).

# Decision

A notebook describes its own design in the note `overview` with the type `Overview`, and `notebook check` holds it to that.

- **What the overview says:** what the notebook is about and where it comes from, where to start, its kinds of note and their directories, the words with a special sense in it, and what is left out. It does not list the notes.
- **What is checked:** every note type and every top-level directory in use is named in backquotes, and every note can be reached from the overview over links and backlinks. A notebook without an overview of this type is not checked for it, so existing ones and agents' memories are unaffected.
- **Terminology has three layers.** Kinds shared by all notebooks (`Concept`, `Playbook`, `Reference`, `Source`, `Example`, `ADR`); the notebook's own kinds, each defined in the overview as a case of a shared one; and the subject's terms, each a note whose description defines it. This is a convention taught by the skill `ontology-pipeline`, not a schema: kbnook does not reject other types.
- **The start advice and the index stay as they are.** Both changes failed their rule.
- **No typed relations and no graph database.** [ADR 7](/adr/0007-expose-the-link-graph-and-define-no-ontology.md) stands.

# Consequences

- A notebook can show that its description of itself is complete. Whether it is *true* still needs a reader.
- Adding a directory or a type to such a notebook makes the check fail until the overview explains it. That is the point, and it is a little more work.
- The gain is in knowing what a notebook is and in keeping it in order. We have no evidence that it makes agents answer better or read less, and two trials that suggest it does not.
- Agents that built a notebook with the changed skill both wrote an overview that passes and used the shared kinds; with the old skill neither did. Readers answered 16 of 16 from either, and read 27% more from the new ones (rule 6).
- A question that asks for a whole set is where agents fail: all seven incomplete answers in the trials. An overview should say how to list its sets.
- `task eval` checks the example notebooks and asks their questions, and a test requires each to have an overview that passes.
- Look at a graph again when a notebook's questions need three links or more and agents fail them.
