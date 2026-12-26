---
type: Reference
title: "OKF Agent Memory: Git-native OKF v0.3 knowledge bundle with a Go CLI and stdio MCP server"
description: "The closest relative of kbnook: the same markdown + YAML (OKF) concept documents with index.md/log.md and BM25 search, but it lives in the project's git repo, layers four scopes, adds code-to-knowledge bindings and quality scorecards, and has no storage abstraction, no concurrency tokens and no remote store."
tags: [agent-memory, bm25, git, go, markdown, mcp, okf, research]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repo: github.com/okf-memory/okf-agent-memory. MIT, Go (module claims zero dependencies), ~908 stars, latest release v0.9.2 (2026-12-10), last push 2026-12-10; maintainer "sknr" (GitHub sponsors page). Local checkout at tmp/okf-agent-memory is at commit 2713efb (2026-12-10), the same as the remote HEAD I cloned.
- Implements Google's OKF **v0.3** (kbnook targets v0.2). The project's pitch is a "Dual-Memory Agent Architecture": a small pushed `AGENTS.md` codex (capped at 400 tokens, written in its own "Agent Action Grammar" micro-syntax) plus a pulled `knowledge/` bundle searched on demand.
- One binary `okf` is CLI, validator and MCP server. README performance and token-saving figures (<300 µs search, ~80% token reduction, ~78-85% via AAG) are **self-reported**; the comparison table with Mem0/Letta latencies is also the project's own and cites no measurement of those systems.

# Memory model
- Unit: a **concept** = one markdown file with YAML frontmatter, ID = relative path. Types seen: Decision, and others free-form (`--type`). Same shape as a kbnook note.
- Metadata: `title`, `description`, `tags`, `status` (draft | stable | deprecated), `stale_after` (date or relative like 90d), `sources`, `generated` vs `verified` trust fields (the convention forbids claiming human verification for generated content), `code_refs` binding a concept to source files, `superseded_by`.
- Relations: markdown links; `okf_relate` appends a link with a description. Graph integrity is validated (broken links, orphans, DAG). Links stay untyped, like kbnook.
- Scopes (4 tiers, higher shadows same ID in lower): `project` (`./knowledge/`, priority 100), `vendor` (`.okf/vendor/<bundle>/`, `@bundle/id`, 70), `user` (`~/.okf/`, `user:id`, 50), `system` (`/etc/okf/`, `system:id`, 10). A bundle's root `index.md` can restrict `scopes: [...]`, fail-closed.

# Write path
- The agent writes explicitly through `okf_create` / `okf_update` / `okf_relate` (or the CLI). Bootstrapped `AGENTS.md` and an embedded skill (`.agents/skills/okf-memory/`) carry the "search-before-write" rule; the server does not enforce it.
- Every create/update appends to `log.md` and updates `index.md` automatically, with an optional `change_note`. Updates apply only supplied fields; empty `tags`/`stale_after` clears them.
- Files are written by temp file + `os.Rename` (pkg/okf/mutate.go). I saw tests named `concurrency_test.go` and `crash_consistency_test.go` but did not verify any version check or lock; I found no optimistic-concurrency token like kbnook's if-version.
- No LLM in the server, no extraction, no automatic dedup beyond the convention. No delete tool in MCP (only deprecate via `status`); `okf changes` mentions "deleted" via the log.

# Storage and retrieval
- Plain files in the repository; git is the history and sync layer. Search is in-memory BM25/TF-IDF over frontmatter and body, rebuilt per process; no embeddings, no database.
- Extra query modes: `--for-path <file>` returns concepts whose `code_refs` govern that file (constraints and active holds before editing); `forwardSupersededResults` redirects hits on superseded concepts to the replacement; freshness enrichment can use git history (`--drift-git` flags concepts whose referenced code changed after them).
- `validate` options: `--strict`, `--drift`, `--stale`, `--scorecard` (three pillars: epistemic maintenance 35%, human stewardship 35%, graph integrity 30%; grade A-F) and `--min-score` as a CI gate.
- Runtime: static Go binary, no CGO claimed, no network for local use.

# MCP and other interfaces
- MCP: stdio only, hand-written JSON-RPC in `pkg/okf/mcp.go` (no MCP SDK). `initialize` advertises resources and prompts but `resources/list` and `prompts/list` return empty lists. Tool results carry `structuredContent`.
- Tools (docs/guides/CLI.md and grep of `mcp.go`): `okf_search` (query, for_path, limit), `okf_show` (concept_id), `okf_changes` (since, until, limit, bundle), `okf_create`, `okf_update`, `okf_relate`, `okf_validate` (strict, stale, stale_within).
- CLI: `search`, `show`, `create`, `update`, `relate`, `changes`, `validate`, `init`, `bootstrap` (scaffolds knowledge/, skill, AGENTS.md, Makefile, tool symlinks), `pull`/`restore`/`vendor` (install external bundles from a registry or git, locked in `okf.lock`), `hub` (end-to-end encrypted sync: AES-256-GCM, Argon2id, content-addressed blind storage, plus an embedded self-hostable server).

# Isolation, sharing and review
- Isolation is by directory (one bundle per project) and by the four scopes; no per-agent notebooks, no auth on the stdio server.
- Sharing: git push/pull of `knowledge/`, installable vendor bundles with a quality gate (`--min-score`), or the encrypted Hub.
- Review: ordinary git diff/PR review of memory changes; `verified.by: human/*` distinguishes human sign-off and the scorecard rewards it. `okf changes --since 7d` gives worklogs.

# Compared with kbnook
It has, kbnook lacks:
- `code_refs` and `search --for-path`: surface decisions that govern a file before it is edited.
- Scorecard and `validate` with link/orphan checks, drift detection against git, CI gating; `generated` vs `verified` provenance.
- Four-tier scope layering with shadowing, and installable third-party knowledge bundles (registry, lock file).
- `okf_relate` tool, `okf_changes` time-range query, `okf_validate`, scaffolding (`bootstrap`) of AGENTS.md and a skill; encrypted hub sync.
- OKF v0.3 support, `superseded_by` forwarding in search.

kbnook has, it lacks:
- Versioned blob store with conditional writes, local directory or S3; safe multi-process writes tested end to end.
- Notebook-per-agent isolation, shared team notebooks, Streamable HTTP, official MCP SDK, MCP resources (`kbnook://`) and resource links.
- BM25F field weighting, accent folding, identifier splitting, backlink boost, citations with byte ranges, bounded `limit`/`cursor` output.
- `note_edit` find/replace, `note_delete`, first-class numbered ADRs with supersession, a capture policy in server instructions.

# Ideas for kbnook
1. **`code_refs`-style frontmatter plus a `path` filter on `note_search`**: lets a coding agent ask "what notes govern this file". Cost: one frontmatter field, one search filter; no ADR conflict (still lexical, no DB). Adds an argument, not a tool (ADR 5).
2. **Lint/validate command** (`kbnook notebook check`): broken links, orphans, overdue `stale_after`, missing descriptions. Cost: CLI-only first, no new MCP tool. Fits ADR 7 since it checks links, not relations.
3. **Superseded forwarding in search**: when a hit is a deprecated/superseded ADR or note, include the replacement hit or a pointer. kbnook already has supersession links on ADRs; cost low.
4. **Generated vs verified trust marker**: kbnook has a generated-by actor; add a `verified_by` field a human sets, and show it on hits. Cost small; no ADR change.

# Sources
- https://github.com/okf-memory/okf-agent-memory (README.md, docs/guides/CLI.md, docs/project/ALTERNATIVES.md, docs/spec/CONVENTION.md)
- pkg/okf/mcp.go, pkg/okf/search.go, pkg/okf/mutate.go in the local checkout /Users/dimetron/p6s/pi-dev/kbnook/tmp/okf-agent-memory (read via a fresh clone of the same commit)
- https://api.github.com/repos/okf-memory/okf-agent-memory (stars, release)
