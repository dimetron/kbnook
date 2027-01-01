---
name: mcp-skills
description: Serve Agent Skills from the kbnook server over MCP (Skills extension, SEP-2640). Use when adding, changing or debugging a skill kbnook publishes to its clients, or the skills/list, skills/get and skill:// surface.
---

# MCP skills

Two things are called skills here. **Repo skills** in `.agents/skills/` guide agents working on this codebase. **Served skills** are published by the kbnook server to its clients, teaching a connected agent how to use kbnook's tools together. This skill is about served skills.

**What is built** (ADR 15): the files in `internal/mcpserver/skills/`, embedded and served as plain resources at `skill://<name>/SKILL.md` by `skills.go`, and named in the server's `instructions`. `.agents/skills/` links to the same files. The `skills/` methods below are not built; add them when a client we use needs them.

## How it works

The Skills extension (`io.modelcontextprotocol/skills`, SEP-2640, Final, extension lifecycle Beta, written against protocol revision `2026-07-28`) is a transport binding only. The skill format is the Agent Skills format unchanged: a directory with a `SKILL.md` carrying `name` and `description` frontmatter, plus optional supporting files.

- **Files are resources.** Every file of a skill is an MCP resource at `skill://<skill-path>/<file-path>`, read with plain `resources/read`. The last segment of `<skill-path>` equals the frontmatter `name`; a skill is identified by the URI of its `SKILL.md`.
- **`skills/list`** returns an entry per skill: `uri`, `frontmatter` (the YAML verbatim as JSON), and `resources`, a complete manifest of `{uri, digest, size}` for every file including `SKILL.md`. Paginated with `cursor`/`nextCursor`.
- **`skills/get`** takes a `SKILL.md` URI and returns the same entry shape for one skill; unknown URI is error `-32602`.
- **`resources/directory/read`** (optional, declared as `directoryRead: true`) lists the direct children of a directory resource.
- **Capability**: the server declares `extensions["io.modelcontextprotocol/skills"]` and the `resources` capability. Clients call the `skills/` methods only after seeing the declaration; to any other client the files are ordinary resources.
- **Results** of all three methods carry `resultType: "complete"`, `ttlMs` and `cacheScope`.

The host does the rest: it builds a registry from entries, fetches lazily (`SKILL.md` on load, a supporting file on read), verifies each read against the manifest's SHA-256 digest and size, compares parsed frontmatter to the entry, and binds user approval to the manifest. A changed manifest revokes approval. Hosts treat served skill content as untrusted, origin-tagged input and ignore `allowed-tools` unless the user approves it.

The full text is the source of truth when a detail matters: `https://github.com/modelcontextprotocol/ext-skills/blob/main/specification/beta/skills.mdx`.

## Server rules

- **Manifest is exact.** `digest` is `sha256:` plus 64 lowercase hex characters over the raw bytes served, and `size` is that byte length. Compute both from the same bytes `resources/read` returns; a host rejects the skill on any mismatch.
- **Manifest is complete.** Every file of the skill appears once, `SKILL.md` included. Per skill: at most 512 files and 16 MiB total.
- **Frontmatter is verbatim.** The entry's `frontmatter` equals the parsed YAML of the served `SKILL.md`, every field, unedited.
- **Stable content.** Served skills are embedded in the binary, so digests change only with a release. Generated content would use `"resources": "dynamic"`, which some hosts refuse to load.
- **Point to skills from `instructions`.** Host support is still rolling out, so name the key skill URI in the server's `instructions`; a host can load a skill from its URI alone.
- **Write for an untrusting host.** A served skill instructs through kbnook's own tools and resources. It works with `allowed-tools` ignored and with host-side code execution gated behind approval.

## Steps

1. **Write the skill** as a directory under the embedded skills root: `SKILL.md` with `name` equal to the directory name and a `description` that states when a client agent should load it. Reference supporting files by relative path.
   Done when the directory is a valid Agent Skill on its own and every tool it names exists on the server.

2. **Serve it.** The first served skill needs the registration code in [`implementation.md`](implementation.md); later skills only need their directory added.
   Done when the server builds and declares the extension.

3. **Test over the protocol** with the in-memory client: `skills/list` contains the entry, every manifest file reads back with matching digest and size, `skills/get` on an unknown URI returns `-32602`.
   Done when that test is green under `go test -race`.

4. **Verify the binary** with the `mcp-verify` skill, then run the gate in `AGENTS.md`.
   Done when the `initialize` line printed by `smoke.sh` shows `io.modelcontextprotocol/skills` under `capabilities.extensions`, `resources` under `capabilities`, and the skill URI in `instructions`.
