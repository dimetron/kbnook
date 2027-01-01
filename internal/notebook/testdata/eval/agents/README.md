# Trials with agents

The questions, with their answers, of rules 4 to 6 in [`PROTOCOL.md`](../PROTOCOL.md),
and what is needed to run such a trial again. It costs model calls, so no
test or task runs it.

1. Write the rule down first, in `PROTOCOL.md`: what changes, what is counted,
   and what result keeps the change.
2. Have questions written by someone who knows neither the change nor that two
   versions are compared. `rule-5.json` shows the kinds: lookup, collect,
   relation, about, absent.
3. Make a directory with `runs.json`, `{"r01": {"data": "<--data directory>",
   "notebook": "<id>"}, ...}`, in random order of the versions. Put the two
   versions in different data directories.
4. Give each agent the prompt below with its run's name, and nothing else.
   `kb.py` answers its commands and writes what each one printed, in bytes, to
   `<run>.log`.
5. Mix the answers of all runs, give them new IDs, and let another agent grade
   them against the answers as correct, partial or wrong.
6. Write the result under the rule, whatever it is.

```
Answer these questions from a notebook of markdown notes. Use only the
notebook, through this command; do not open files directly, use the web, or
answer from memory.

    kb.py <dir> r01 note search "two to four words" [--limit N]
    kb.py <dir> r01 note read <id> [--offset N]
    kb.py <dir> r01 note list [--prefix p/] [--type T] [--tag t] [--linked-to id] [--limit N] [--cursor C]

- Start of a task: `note read index` for the table of contents, or `note
  search` for what you need. Read before you assume.
- `note read` also prints the note's links and the notes that link to it.
- A search marked weak may not answer: search once more in other words before
  you conclude that it is not recorded.
- Lists are cut at a limit and say how to get the rest. For a question that
  asks for a set, give the complete set.
- If the notebook does not say, answer "not recorded". Do not guess.

Questions: ...

Write the answers to <dir>/r01.json as {"<question id>": "<answer, one to
three sentences>", ...}. Then reply only "done".
```
