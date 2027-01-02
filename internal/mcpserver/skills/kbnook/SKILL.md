---
name: kbnook
description: Use kbnook as long-term memory and a knowledge base, through its MCP tools or the `kbnook` shell commands. Use at the start of a task to recall earlier work, when you learn a decision, correction or preference worth keeping, when a note is wrong, or when building or importing a notebook.
---

# Using kbnook

kbnook keeps knowledge in **notebooks**: separate wikis of markdown **notes** (OKF v0.2). Your own notebook persists across sessions and is your long-term memory.

## The policy

The server states these three rules in its instructions; follow them in either interface.

1. **Search first.** Search before answering from assumption whenever earlier work may have recorded something. An empty result means nothing was recorded, not that the thing is false: treat it as a gap to investigate.
2. **Store what cost effort.** Decisions and their reasons, corrections, preferences, and what took effort to find out. Do not store what the code or its docs already say, conversation summaries, guesses or secrets.
3. **Fix in place.** When a note is wrong or outdated, change that note (`note_edit` or `note_write`). Do not write a second one.

## Workflow

1. **Start of a task:** go from little to much, and stop when you have the answer.
   - A fact: `note_search` in two to four words that name the subject. On `weak: true`, search once more in other words, then treat it as not recorded.
   - A whole set ("which ones ..."): `note_list` by `type`, `tag`, `prefix` or `linked_to`, through every page. A search shows only the best hits.
   - What is here at all: `index`, or in a notebook you do not know the note `overview`, which says what it holds, its kinds of note and what is left out. An index of a thousand notes is long; search instead.
   Read the hits before assuming.
2. **While working:** when you learn something durable, `note_write` one focused note per topic, with a `type` the notebook already uses (`Concept`, `Playbook`, `Reference`, `Source`, `Example`), a one-line `description` and a `summary` for the log. Link related notes with markdown links to `/<id>.md`; links are the only graph, and `note_read` returns a note's links and backlinks.
3. **Changing a note:** `note_edit` replaces the exact text `old_text`, which must occur once, with `new_text`; without `old_text` it appends. It does not need the whole note resent, and it keeps what others changed elsewhere in the note. To replace a whole note only if nobody changed it since you read it, use `note_write` with its `version` as `if_version`. In a shell these are `--old`, `--new` and `--if-version`.
4. **Architecture decisions:** `adr_create` records a numbered ADR; `adr_update` moves it from proposed to accepted or rejected. To reverse one, create a new ADR that supersedes it.
5. **Before ending:** if you made or changed a decision, check it is recorded.

## IDs

- A note ID is its path without `.md`: slash-separated segments of lowercase letters, digits, `-`, `_` or `.`, such as `projects/kbnook` or `topics/graph-engineering`. Group notes with prefixes.
- `index` and `log` are the server's own and read-only. Do not write them.
- A notebook ID is one such segment, at most 64 characters. Your session's own notebook is created on first use; any other must exist (`notebook_create`).
- Set `stale_after` (`30d`, `2w`, a date) on facts that go out of date, and `status` to `draft`, `stable` or `deprecated`.

## Tools and their commands

Every tool has a shell command with the same fields (`--json` prints the tool's result).

| Tool | Command | For |
|---|---|---|
| `notebook_list` / `notebook_create` | `notebook list` / `notebook create <id>` | finding or making a notebook |
| `note_search` | `note search <query>` | ranked full-text search; `--notebooks` or `notebooks` searches several |
| `note_read` | `note read <id>` | body, links, backlinks; `offset` reads the rest of a long note |
| `note_list` | `note list` | by `prefix`, `type`, `tag`, or notes linking to one |
| `note_write` | `note write <id> --body-file -` | create or replace; omitted fields keep their values |
| `note_edit` | `note edit <id> --old … --new …` | replace text or append |
| `note_delete` | `note delete <id>` | remove a note |
| `adr_create` / `adr_update` | `adr create <title>` / `adr update <adr> <status>` | decisions |

Three commands have no tool, because they are for a person or CI rather than a
model: `notebook check` reports broken links, bad frontmatter, index gaps and
an `overview` that leaves something out (`--fix` regenerates the index),
`notebook eval <file>` asks the notebook a list of questions, and `notebook report <id> --out <dir>` writes
the notebook as a static HTML site, one page per note.

Notes are also MCP resources at `kbnook://<notebook>/<id>`; search hits and writes return links to them. Reading a resource never creates a notebook.

## Shell use

Flags that say where notebooks live go **before** the command:

```
kbnook --data ./kb --notebook agent-x note search "retry policy"
kbnook --data ./kb --notebook agent-x note write projects/api --description "API decisions" --tags api --body-file - <<'MD'
# API
...
MD
```

`--data` is a directory (default `~/.kbnook`) or `s3://bucket/prefix`; the same values come from `KBNOOK_DATA` and `KBNOOK_NOTEBOOK`. Set `--actor human:<name>` so the log says who changed what. Passing flags through the environment is easiest in scripts.

To import files, loop `note write <id> --body-file -` over them, with IDs from the paths. To build a notebook for a whole domain, use the skill `ontology-pipeline`; to make a course from one book, `book-to-course`.

## Reading results

- **Lists and searches are paged.** Pass `cursor` from `next_cursor` for more; set `limit` to bound output.
- **Long notes are cut** with a `[truncated: …]` marker that names the `offset` to continue from.
- **Errors tell you the fix.** "Not found" names `note_list`/`note_search`; an invalid ID shows the format. Read the message before retrying.
- **A write warns about similar notes.** If one fits, `note_edit` it instead of keeping a near-duplicate.
