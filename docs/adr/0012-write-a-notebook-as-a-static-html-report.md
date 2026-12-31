---
type: ADR
title: Write a notebook as a static HTML report
description: "`kbnook notebook report <id> --out <dir>` writes the notebook as a static site, as a command and not an MCP tool."
tags: [adr]
status: stable
generated: { by: claude-code/opus-4.5, at: 2026-12-30T00:00:00Z }
adr_status: accepted
---

# Context

A notebook is a bundle of markdown files. An agent reads it through `note_read`,
`note_list` and `note_search`, and a person can read the files; but a reader
who wants the notebook as a whole, with the markdown rendered, its tables drawn
and its links clickable, has to run a server, use an MCP client, or open the
files one at a time. The examples under `examples/` show the gap: a hundred
notes about one subject, readable only as raw markdown or through a tool.

The obvious alternative to a generator is serving the notebook over HTTP and
rendering server-side. That would add a second HTTP surface beside the MCP
endpoint, state to keep, and a way to read a notebook without the write
checks; and publishing a notebook to a person who is not running kbnook would
still need an export. A static site has neither problem: it is a directory of
HTML files, opens from `file://`, and can be deployed anywhere.

# Decision

`kbnook notebook report <id> --out <dir>` writes a notebook as a static
HTML site: an index page and one page per note. It is a shell command only,
not an MCP tool, so the surface of ten tools does not change
([ADR 5](/adr/0005-keep-the-mcp-surface-to-ten-tools.md)).

- **It is a command, not a tool.** Generating a report is an operator or
  publish action, like `notebook check` ([ADR 9](/adr/0009-close-five-gaps-found-by-comparing-kbnook-with-kbdb.md),
  item 3). The model gains nothing from making another model read it, and an MCP
  tool costs context in every session of every agent.
- **The site follows the bundle.** A note `tools/hunk` becomes `tools/hunk.html`,
  so a link to another note is the same relative path with `.html` in place of
  `.md`. A note at the bundle root is the root page. `index.html` is the
  notebook's front page, grouped by top-level directory; the bundle's own
  `index.md` and `log.md` are reserved and get no page.
- **Links are rewritten, the graph is kept.** A markdown link that names a note
  in the notebook points at that note's page, on the same relative path, with the
  anchor it asked for; a link to a note that does not exist is shown as text and
  not as a dead link. Each page ends with its links and backlinks, the same edges
  `Service.Graph` reports, resolved from one listing.
- **Markdown is rendered with goldmark.** It brings tables, footnotes, task
  lists (their boxes become ☑ and ☐) and strikethrough, and anchors on headings. A note is written by an agent, so the
  rendered HTML is sanitized before it is written: the tags a document needs,
  the attributes that carry no script, and links to http, https, mailto and to
  paths inside the report. A script, a handler, a style or a `javascript:`
  link is dropped or unwrapped rather than shown. The sanitizer is
  `internal/cli/sanitize.go`; `TestSanitizeDropsWhatRunsCode` holds it.
- **The stylesheet is inline.** A report is a directory of HTML files with no
  assets to copy, and it has a dark theme for a reader whose system asks for
  one.
- **Writing replaces only its own pages.** A report lists the pages it wrote in
  `.kbnook-report.json` beside them. The next one replaces those pages and
  removes the ones whose note is gone, so a deleted note does not stay
  published. If a page would replace a file that is not on the list, or the list
  is of another notebook, the command fails before it changes anything. A file
  that another program creates after that check is kept too, and the command
  fails there; only on a file system without hard links can one created at that
  very moment be replaced. It
  follows no symbolic link below the directory. Two reports to one directory take
  turns on a lock file, `.kbnook-report.lock`, which stays there, empty.
- **The notes are read once**, in one listing, by `notebook.Service.AllNotes`.
  That is not a snapshot: a note written while the report reads may be in it as
  it was or as it became, as with every other reader. A notebook that does not exist is an error, also
  when it is the default one, which other commands create on first use.

# Consequences

- `internal/cli` gains the first dependency the module did not already have:
  `github.com/yuin/goldmark` and, for the sanitizer, `golang.org/x/net/html`
  (which the S3 client already pulls in transitively). The domain is untouched
  apart from exporting `ResolveLink`, the rule the link graph already used, so
  the report and the graph agree on which links are edges, and `AllNotes`.
- A directory that already holds a site, such as one with its own `index.html`,
  cannot take a report. The report needs a directory of its own or one whose
  files do not share names with its pages.
- A note that is edited, added or deleted needs a new report to be seen; the
  report is a build artifact, not a cached view. Nothing in the store knows it
  exists, which is also why it cannot go stale on its own.
- Images a note points at with a relative path are left as they are and are not
  copied: a report is of the notes, not of a bundle's other files. A note that
  embeds an image shows a broken image until the file is placed beside the page.
- The report is the third reader of a notebook, beside the MCP surface and the
  commands. A change to how a note is rendered or a link is resolved now has to
  keep the report in step, and `TestNotebookReportWritesASite` checks it.
