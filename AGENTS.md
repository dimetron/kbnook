# KBnoOK

A Go MCP server for AI Knowledge Notebooks: agents create notebooks, write notes and decision records, and search them through MCP tools, or through the same operations as shell commands. Each agent uses its own notebook as long-term memory.

Design and its reasons: `docs/architecture.md` and the ADRs in `docs/adr/`. A decision that changes one of them is recorded as a new ADR.

## Domain

Use these words in code, tool names and docs; one word per concept.

- **Notebook**: a named collection of notes about one subject or belonging to one agent, stored as one OKF v0.2 bundle. The unit of isolation: every tool works on one notebook, the session's own unless the call names another.
- **Note**: markdown written by an agent or a human inside a notebook, stored as one OKF concept document. Mutable. Its ID is its path in the bundle without `.md`.
- **ADR**: a note of type `ADR` under `adr/`, numbered, with a decision status and supersession links.
- **Overview**: the note `overview` with the type `Overview`, in which a notebook describes itself: its kinds of note, where they are, words with a special sense, what is left out. `notebook check` holds it to that (ADR 14).
- **Index** and **log**: `index.md` and `log.md` at the root of a bundle, maintained by the server and read-only to callers.
- **Link**: a markdown link from one note to another in the same notebook. Links are untyped and are the notebook's only graph; there are no entity or relation records (ADR 7).
- **Source**: material a note derives from. Not ingested yet: OKF's `sources` frontmatter is preserved on notes but not interpreted.
- **Citation**: a pointer to a passage (note ID + byte range). Search hits carry one into the matched note.

## Stack

- Go, version pinned by `go.mod`.
- MCP: the official SDK, `github.com/modelcontextprotocol/go-sdk/mcp` (v1.9+). Its API moves between minor versions: read `go doc github.com/modelcontextprotocol/go-sdk/mcp <Symbol>` for the pinned version before using a symbol from memory.
- Transports: stdio by default, Streamable HTTP behind a `--http` flag. One `*mcp.Server` constructor serves both.
- Storage: no database. `notebook.Store` is a key space of versioned blobs with conditional writes, on a local directory (default) or S3 through `github.com/minio/minio-go/v7`.
- Standard library first (`log/slog`, `net/http`, `testing`). A new dependency needs a reason written in the commit message.

## Layout

Standard Go layout: one binary under `cmd/`, everything else under `internal/`.

```
cmd/kbnook/          main: flags, wiring, transport selection. No logic.
internal/notebook/   domain: types, rules, the Store interface it needs. Imports no MCP, no SQL.
internal/store/      persistence implementing notebook.Store: FS and S3.
internal/filelock/   locks between processes, for the store and the report.
internal/mcpserver/  MCP surface: one file per tool group, thin handlers that call internal/notebook.
internal/cli/        the same operations as shell commands (`kbnook note read ...`), calling internal/notebook.
docs/                the project's own OKF bundle: architecture and ADRs, written with kbnook.
tmp/                 scratch and reference checkouts; ignored by git, never imported.
```

Dependencies point inward: `mcpserver` and `cli` → `notebook` ← `store`. `cmd/kbnook` is the only package that knows all of them.

## Go practices

- **Interfaces at the consumer.** The package that calls a dependency declares the interface it needs; constructors return concrete types.
- **Explicit wiring.** Dependencies are constructor arguments built in `main`; package-level state is limited to constants and sentinel errors. The one exception is `main.version`, which the linker sets in release builds.
- **`context.Context` first**, passed from the MCP handler down to the store.
- **Errors**: wrap with `fmt.Errorf("doing x: %w", err)`; the domain exports sentinels (`notebook.ErrNotFound`, `notebook.ErrConflict`) and callers test with `errors.Is`.
- **Logging**: `log/slog`, structured, to **stderr**. On stdio, stdout is the protocol stream; one stray byte there corrupts the session.
- **Tests**: stdlib `testing`, table-driven, `t.Context()`, real `store.FS` on a `t.TempDir()` rather than mocks. Both stores pass the one contract in `internal/store/store_test.go`; the S3 run needs `KBNOOK_TEST_S3_BUCKET` (see `README.md`). `cmd/kbnook/e2e_test.go` runs the built binary as separate processes, on a directory always and on S3 with `task test:e2e`: anything that must hold between a server and a command is tested there.
- **Search changes** are judged by `task eval`: queries over the notebook in `docs/`, and those of the private repository `kbnook-examples` when it is checked out in `tmp/`, with their limits in `internal/notebook/testdata/eval/README.md` (ADR 11, ADR 13). Whether a change helps an *agent* is tried with agents, by a rule written down first: `internal/notebook/testdata/eval/PROTOCOL.md`.
- **`docs/` and the example notebooks** keep an overview that passes `notebook check`; a test holds them to it. The examples are in the private repository `kbnook-examples`, since their notes derive from the work of others: do not add such notebooks here.
- **Names**: short lowercase packages named for what they provide (`notebook`, `store`); a symbol reads well with its package prefix (`notebook.Service`, `store.Open`).

## MCP conventions

- **Tool names** are `noun_verb` in snake_case: `notebook_create`, `note_search`, `adr_create`.
- **`notebook` is optional on every tool** and defaults to the session's own notebook; keep it that way on new tools.
- **Typed handlers**: register with the generic `mcp.AddTool` and input/output structs. Schemas come from the structs; `jsonschema:"..."` tags are the per-argument documentation the model reads.
- **Tool errors are results.** Returning a Go `error` from a typed handler yields `isError: true` with the message as content. Write that message for the calling model: what was wrong and what to try next.
- **Bounded output.** Every list or search tool takes `limit` and `cursor` and returns `next_cursor`; long text is truncated with an explicit marker and a way to fetch the rest.
- **Every tool has a shell command** in `internal/cli`, named `<noun> <verb>` after it, whose `--json` output uses the tool result's field names (ADR 8). Add or change them together.
- **Annotations** state the truth: `ReadOnlyHint` on reads, `IdempotentHint` where repeats are safe, `DestructiveHint` on deletes.

## Done means

```
gofmt -l cmd internal && go vet ./... && go test -race ./...
```

`gofmt -l` prints nothing and the rest passes. `task check` runs the same gate; `task` lists the other commands (`Taskfile.yml`). A change to the MCP surface is also verified over the real protocol with the `mcp-verify` skill.

## Before a pull request

Always have Codex review the committed branch before opening a pull request, and again before pushing more commits to an open one. In Claude Code, run the script behind `/codex:review`, with the PR's base branch as `--base`:

```
node "<codex plugin root>/scripts/codex-companion.mjs" review --base main
```

Reproduce each finding. Fix the real ones, each with a test that fails without the fix, then review again until no real finding is left. List in the PR body any finding you leave open and why. If Codex cannot run, say so and ask before opening the PR.

## Skills

In `.agents/skills/`; `kbnook`, `ontology-pipeline` and `book-to-course` are links into `internal/mcpserver/skills/`, from where the server also gives them to its clients (ADR 15):

- `go-senior`: writing, refactoring or reviewing Go code; the patterns behind the practices above.
- `mcp-tool`: adding or changing a tool, resource or prompt.
- `mcp-skills`: serving Agent Skills to clients over MCP (`skills/list`, `skills/get`, `skill://` resources).
- `mcp-verify`: exercising the built server over stdio.
- `kbnook`: using kbnook as memory and knowledge base, through its tools or commands.
- `ontology-pipeline`: building or repairing a notebook for a whole domain, starting from the questions it must answer.
- `book-to-course`: turning a book into a course of lessons, key terms and quizzes cited to the page, and teaching from it.
- `note-refine`: checking notes against the sources they name, and proposing cited edits for approval.
