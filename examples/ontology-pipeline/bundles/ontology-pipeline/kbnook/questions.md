---
type: Reference
title: Questions this notebook answers
description: "The notebook's own competency questions, each with the note that must answer it."
tags: [evaluation, kbnook]
generated: { by: claude-code/opus-5.6, at: 2026-12-31T01:03:13Z }
---

# Questions this notebook answers

[Competency questions](/practices/competency-questions.md) for the notebook itself. They are in `questions.json` beside the bundle, each with the note that must be among the first five hits. After a change, ask them all:

```
kbnook --data examples/ontology-pipeline --notebook ontology-pipeline notebook eval examples/ontology-pipeline/questions.json
```

The last three are outside its subject. For those a search must come back weak.

A wider set, written by others than the author of the notes, is in `internal/notebook/testdata/eval/ontology-pipeline`.
