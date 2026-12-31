---
type: Playbook
title: Competency questions
description: "Plain-language questions with definite answers that set a model's scope and serve as its acceptance tests. They tell when the model is done."
tags: [evaluation, practice]
generated: { by: claude-code/opus-5.6, at: 2026-12-31T01:03:13Z }
---

# Competency questions

A competency question is one the finished system must be able to answer, with an answer that is clearly right or wrong. "Which suppliers failed inspection in the last year?" is one. "Improve supply chain visibility" is not (p. 298). The idea goes back to Grüninger and Fox (1995).

They do three jobs (pp. 192-193):

1. **Scope.** What no question needs is left out, on purpose.
2. **Acceptance.** They are the test suite: a question that returns nothing, or the wrong thing, points at the gap.
3. **Communication.** Someone who cannot read the model can read the questions.

## Using them

- Write them before the model, with the people who will ask them.
- Keep the expected answer beside each question, so a machine can check it.
- Keep them for the life of the model. A change request names the question that motivates it, and coverage is tracked by version (pp. 238-240).
- A language model is good at proposing candidates; a person still judges each one (p. 244).

This notebook has [its own](/kbnook/questions.md).
