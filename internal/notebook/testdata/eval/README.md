# Retrieval evaluation

Questions asked of real notebooks, for `internal/notebook/eval_test.go`. Run
`task eval` to see the numbers. The decision they support is ADR 11.

| Notebook | Notes | Queries | In git with the evaluation |
|---|---|---|---|
| `docs` | 31 | 45 | yes |
| `ai-engineering` | 150 | 45 | when `examples/ai-engineering` is |
| `thoughtworks-radar` | 35 | 120, in two sets | when `examples/thoughtworks-radar` is |
| `ontology-pipeline` | 16 | 60 | when `examples/ontology-pipeline` is |
| `okf-agent-memory` | 32 | 60 | no: a checkout under `tmp/` |

A notebook that is not there is skipped.

## The data

`queries*.json` holds objects with

- `kind`: `same` (the note's own words), `other` (the searcher's words: an
  acronym, a synonym, an older name) or `none` (no note answers it);
- `query`, and for `other` a `retry`, the next thing the searcher would type;
- `want`: every note that answers it.

`aliases.json` holds other names for the subjects of notes.

## How it was made

Each file was written by a separate language-model agent (Claude) that had
read the notebook. None of them saw the ranking code, a search result, or
another author's file. The queries were not edited afterwards. Acceptance
rules were written down before each confirming run: see
[`PROTOCOL.md`](PROTOCOL.md).

## What it cannot show

- The authors are language models of one family, so their words for a thing
  agree more often than different people's would.
- They had read the notes they wrote queries for. A searcher who has not
  would miss more often.
- It measures whether search returns the right note, not whether an agent
  then uses it well.
- `want` was not checked by a second judge.
