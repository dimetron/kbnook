---
type: ADR
title: Serve a skill that turns a book into a course
description: "The server carries a third skill, `book-to-course`, and nothing else is added."
tags: [adr]
status: draft
generated: { by: "agent:claude-code", at: 2027-01-02T12:33:30Z }
adr_status: proposed
---

# Context

People turn books into courses with tools such as NotebookLM (renamed Gemini Notebook in 2026): a syllabus, a few lessons, key terms, quizzes, and answers that cite the page. We were asked to offer that workflow in kbnook.

Most of it is writing and asking, which the agent does. What kbnook adds is that the course stays, can be searched and corrected, and that the agent remembers what the learner missed.

Options: tools that import books and make quizzes; interpreting OKF's `sources` field so that a note can cite a page; or a skill that uses what is there.

# Decision

The server carries a third skill, `book-to-course`, and nothing else is added. It is served and linked as the two of [ADR 15](/adr/0015-serve-two-skills-as-resources-and-make-the-index-on-read.md) are, at `skill://book-to-course/SKILL.md`.

- **One notebook for a course.** A note on the book, about five lessons with one goal each, a note for each key term, a quiz for each lesson and a final. The overview is the syllabus.
- **Claims carry their place.** Under `# Sources` a claim has its page, or chapter and paragraph, and a short exact quote. The skill has each quote looked up in the book before the course is done.
- **The learner's record is in the tutor's own notebook**, not in the course: a course can be shared, and what someone got wrong is theirs.
- **Audio, video and pictures are left out.** Other tools make them from a lesson note.

# Consequences

- No new tool, flag, note field or dependency. `Lesson` and `Quiz` are kinds of such a notebook, explained in its overview ([ADR 14](/adr/0014-let-a-notebook-describe-itself-in-an-overview-that-is.md)), not known to the code.
- kbnook still reads no PDF or EPUB. The agent needs a way to extract the text.
- A citation is text, which a person or a script can check against the book and kbnook cannot. If that is not enough in use, interpreting `sources` is the next step and a decision of its own.
- A quiz note holds its answers. That the learner does not see them depends on the agent.
- A course from a copyrighted book is for private study. The skill says so; kbnook cannot enforce it.
- We tried the skill once, on a public-domain book of seven chapters: an agent that had only the skill wrote 32 notes that pass `notebook check`, and a script found all 80 of its quotes in the book. Another taught a simulated learner for two days and kept the record right. Both trials led to changes in the skill, which were not tried again. It was not tried on a long book, a PDF, or a real learner.
