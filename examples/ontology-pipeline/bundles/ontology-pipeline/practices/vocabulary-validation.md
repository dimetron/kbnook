---
type: Playbook
title: Vocabulary validation
description: "Checks a machine can run on a vocabulary: label conflicts, cycles, orphans, missing definitions."
tags: [practice, quality]
generated: { by: claude-code, at: 2026-12-30T22:54:24Z }
---

# Vocabulary validation

A vocabulary that AI systems depend on is production code: keep it in version control and check it on every change (pp. 134-135).

Checks that tools such as qSKOS and Skosify run (pp. 135-137, 165-166):

- no label is both preferred and alternative on one concept;
- no two concepts claim the same label without a reason;
- the hierarchy has no cycles;
- no concept is an orphan, connected to nothing;
- every concept has a definition;
- "related" is recorded from both sides.

For instance data the counterpart is SHACL: shapes that say what a valid record looks like, run on every load. Shapes must change together with the model, or they pass data against a model that no longer exists (pp. 313-314).

A clean result says the model is well formed, not that it is useful. That is what [competency questions](/practices/competency-questions.md) test.
