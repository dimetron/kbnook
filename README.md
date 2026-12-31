# KBnoOK

An MCP server that gives AI agents knowledge notebooks: isolated wikis of markdown notes that an agent writes, reads, searches and updates through MCP tools.

- **Agent memory.** Every agent gets its own notebook and uses it by default, so its notes persist across sessions and never mix with another agent's.
- **Open format.** A notebook is a directory of markdown files in the [Open Knowledge Format](https://github.com/GoogleCloudPlatform/knowledge-catalog/blob/main/okf/SPEC.md) (OKF v0.2). People can read, edit and version the same files.
- **A graph, not an ontology.** Notes link to each other with markdown links; every read returns a note's links and backlinks, so an agent can walk from one fact to the ones around it.
- **Decision records.** Architecture decisions are numbered ADRs with status and supersession handled by the server.
- **Small to run.** One static binary or a 22 MB container. Notebooks live in a local directory by default or in S3. There is no database.

The design and its reasons are in [docs/architecture.md](docs/architecture.md) and the ADRs under [docs/adr/](docs/adr/).

## Install

- **Binary:** download an archive for your platform from the [releases](https://github.com/dimetron/kbnook/releases), or `go install github.com/dimetron/kbnook/cmd/kbnook@latest`.
- **Image:** `docker pull ghcr.io/dimetron/kbnook:latest` (linux/amd64 and linux/arm64).

## Run

Locally over stdio, with notebooks in `~/.kbnook`:

```sh
kbnook --notebook my-agent
```

In Docker over Streamable HTTP, with notebooks on a volume:

```sh
docker compose up --build
# MCP endpoint: http://localhost:8080/mcp/<notebook>
```

In Docker with notebooks in S3 (a local MinIO here):

```sh
docker compose -f compose.yaml -f compose.s3.yaml up --build
```

For AWS S3, set `KBNOOK_DATA=s3://bucket/prefix` and give the container a role or `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`. The bucket must exist. The S3 service must support conditional writes (`If-Match` / `If-None-Match` on PutObject); AWS S3, MinIO and RustFS do; the end-to-end tests run against RustFS.

If port 8080 is taken, set `KBNOOK_PORT`: `KBNOOK_PORT=18080 docker compose up`.

## Connect an agent

Each agent names its own notebook, in the URL over HTTP or with a flag on stdio. The notebook is created the first time the agent uses it.

Claude Code, over HTTP:

```sh
claude mcp add --transport http kbnook http://localhost:8080/mcp/claude-code
```

Any client, over stdio:

```json
{
  "mcpServers": {
    "kbnook": {
      "command": "/path/to/kbnook",
      "args": ["--notebook", "my-agent"]
    }
  }
}
```

kagent, in a cluster: [`examples/kagent`](examples/kagent/README.md) has the server's manifests, a `RemoteMCPServer` and an Agent that uses a notebook as its memory.

Two agents that should share memory use the same notebook name. Shared knowledge beside private memory goes in a separate notebook made with `notebook_create` and named in the `notebook` argument.

## Tools

| Tool | What it does |
|---|---|
| `notebook_list` | List notebooks and report which one is the caller's own. |
| `notebook_create` | Create a shared notebook. |
| `note_write` | Create or replace a note. Omitted fields keep their value. Supports `if_version`, `create_only` and `stale_after`. On creation it returns `similar`: existing notes that may already say the same. |
| `note_read` | Read a note, in parts if it is long, with its links and backlinks. Lists the earlier versions it keeps; `version` reads one back, including for a deleted note. `index` is the table of contents and `log` the change history. |
| `note_edit` | Replace exact text in a note, or append to it. |
| `note_list` | List notes by ID prefix, type or tag, or the notes that link to a given note. |
| `note_search` | Full-text search ranked with BM25F: hits with a score from 0 to 1, the terms that matched, a snippet and the byte range of the match. `weak` marks a result that may not answer the query. `notebooks` searches up to eight notebooks in one call. |
| `note_delete` | Delete a note. |
| `adr_create` | Record a decision as the next numbered ADR, optionally superseding earlier ones. |
| `adr_update` | Change an ADR's status: proposed, accepted, rejected or deprecated. |

Every tool takes an optional `notebook`; without it the call goes to the caller's own notebook.

## Command line

The same binary runs each tool as a shell command, with no MCP client: for looking something up, for scripts and CI, and for agents that have a shell.

```sh
kbnook note write ops/retry --body-file retry.md --tags ops     # or --body-file - for stdin
kbnook note read ops/retry                                      # --raw prints only the body
kbnook note history ops/retry                                   # earlier versions, newest first
kbnook note read ops/retry --version 5f6e3231665136c8           # what it said then
kbnook note search retry policy
kbnook note search retry policy --notebooks default,team       # several notebooks at once
kbnook notebook check --fix                                     # report problems, regenerate the index
kbnook notebook eval questions.json                             # which questions miss their note
kbnook notebook report default --out site/                      # the notebook as a static HTML site
kbnook note list --prefix adr/
kbnook adr create "Use plain files" --decision "We store notes as files." --status accepted
kbnook --notebook team note list --json | jq -r '.notes[].id'
```

| Command | Tool it mirrors |
|---|---|
| `notebook list`, `notebook create <id>` | `notebook_list`, `notebook_create` |
| `notebook check` | none; maintenance, and the way a copied-in bundle gets indexed |
| `notebook eval <file>` | none; asks a JSON list of `{"query", "want"}` and exits nonzero when notes are not found |
| `notebook report <id>` | none; a static site of the notebook, for a person to read |
| `note write <id>`, `note read <id>`, `note edit <id>` | `note_write`, `note_read`, `note_edit` |
| `note list`, `note search <query>`, `note delete <id>` | `note_list`, `note_search`, `note_delete` |
| `note history <id>` | no tool; the earlier versions `note_read` lists |
| `adr create <title>`, `adr update <adr> <status>` | `adr_create`, `adr_update` |
| `serve` | the MCP server; also what `kbnook` does without a command |

`--data`, `--notebook` and the S3 flags go before the command and work as they do for the server. Every command takes `-h`, and `--json` to print the fields the matching tool returns. `kbnook help` lists the commands.

With the image: `docker run --rm -v kbnook-data:/data ghcr.io/dimetron/kbnook note list`.

Commands can run beside a server, or beside each other, on the same directory or bucket: a write that collides with another is refused with a conflict or retried, never lost.

## Configuration

| Flag | Environment | Default | Meaning |
|---|---|---|---|
| `--data` | `KBNOOK_DATA` | `~/.kbnook` (`/data` in the image) | a directory, or `s3://bucket/prefix` |
| `--http` | `KBNOOK_HTTP` | stdio (`:8080` in the image) | listen address for Streamable HTTP |
| `--notebook` | `KBNOOK_NOTEBOOK` | `default` | notebook used when the URL or call names none |
| `--s3-endpoint` | `AWS_ENDPOINT_URL_S3` | AWS S3 | endpoint of an S3-compatible service |
| `--s3-region` | `AWS_REGION` | | bucket region |
| `--actor` | `KBNOOK_ACTOR` | `kbnook-cli/<version>` | who the changes made by shell commands are attributed to, e.g. `human:ada` |
| | `KBNOOK_TOKEN` | | require `Authorization: Bearer <token>` on HTTP |

`GET /healthz` answers `ok` without a token.

Notebooks separate data, not users: anyone who can reach the server can name any notebook. Set `KBNOOK_TOKEN` when the port is reachable by anything you do not trust, and run one server per trust boundary.

## What a notebook looks like

```
~/.kbnook/
  notebooks/my-agent.json
  bundles/my-agent/
    index.md                     table of contents, kept by the server
    log.md                       change history, newest first
    projects/kbnook.md
    adr/0001-use-okf.md
  history/my-agent/projects/kbnook/
    20261220T100000.000000000Z-5f6e3231665136c8.md   content a change replaced
```

```markdown
---
type: Note
title: Deploy checklist
description: What to verify before and after a production deploy.
tags: [deploy, oncall]
generated: { by: claude-code/2.1, at: 2026-12-20T10:00:00Z }
---

# Before
...
```

Files edited by hand are picked up on the next read or search. Frontmatter keys the server does not use, such as OKF's `sources` and `verified`, are preserved when it rewrites a note.

## Develop

Commands are tasks in `Taskfile.yml` ([Task](https://taskfile.dev)); `task` lists them.

```sh
task check      # format check, go vet, race tests: the gate
task test:s3    # the store contract against a throwaway MinIO in Docker
task test:e2e   # the store contract and the end-to-end tests against a throwaway RustFS in Docker
task verify     # smoke-test the built binary over stdio
task docker:up KBNOOK_PORT=18080
```

A `v*` tag releases: `.github/workflows/release.yaml` publishes the image and runs GoReleaser for the binaries. `task release:snapshot` builds the same archives locally.

Without Task, the gate is `gofmt -l cmd internal && go vet ./... && go test -race ./...`.

`AGENTS.md` holds the conventions for working on the code.
