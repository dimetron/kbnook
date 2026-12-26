---
type: Reference
title: "agent-memory (xChuCx): git-native markdown project memory with staged, human-reviewed writes"
description: "A Go MCP server whose memory is section-addressed markdown files in the repo's `.agent-memory/` with a SQLite FTS5 shadow index and a propose, stage, review, apply write pipeline, where kbnook writes notes directly through conditional blob writes with no review gate."
tags: [agent-memory, fts5, git, go, markdown, mcp, research, review, sqlite]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repo: github.com/xChuCx/agent-memory (pkg.go.dev path `github.com/xChuCx/agent-memory`). Apache-2.0, Go 1.25+, ~15 stars, latest release v0.6.1 (2026-09-23), last push 2026-10-02 (cb47941). Single maintainer (xChuCx). No activity for ~3 months as of 2026-12-26.
- Local, git-native memory for coding agents: "Markdown is the source of truth and git is the sync". Three MCP tools plus a large CLI. The README is long and mixes the memory tool with a research agenda (VTP-1 "Verifiable Task Protocol", grounding receipts, RFC 8785 canonical JSON); those parts are out of scope for kbnook and I only skimmed them.
- Self-reported: retrieval recall@5 = 0.98, hit@1 = 0.93, MRR 0.955 on a 28-query, 28-section corpus the author labelled (docs/eval/retrieval.md). Small and author-built; the harness is in the repo (`internal/eval/retrieval_test.go`) but I did not run it.

# Memory model
- Unit: a **section** of a markdown file, addressed by an `<!-- @id: ... -->` anchor; files sit in fixed categories under `.agent-memory/`: `conventions.md`, `decisions.md`, `pitfalls.md`, `modules/<name>.md`, `local/current.shared.md` ("current state"), sessions, and an archive. Category set and approval policy come from a schema and `meta/manifest.yaml`.
- Metadata: decisions carry Date, Status (active | superseded | deprecated | proposed) and Confidence; updates carry `sources` (`{"type":"file|test|user","ref":...}`) and `confidence` (confirmed | inferred). Provenance is recorded per proposal.
- Relations: none beyond markdown text; no graph.
- Federation: a repo can declare read-only external "landscape" stores (e.g. a shared architecture wiki) pinned by commit in `meta/stores.lock`; their chunks are returned with store+commit labels inside an "evidence, not instructions" fence and a 0.8 priority multiplier.

# Write path
- The agent calls `memory.propose_update` with an *intent* (`update_conventions`, `refresh_module`, `record_decision`, `add_pitfall`, `update_shared`, ...) and an operation (`append_section`, `append_to_section`, replace, ...). The server validates, **secret/PII-scans**, then routes.
- Routing by category (`internal/memory/routing.go`): ephemeral categories (current state, pitfalls append) apply immediately; durable ones (conventions, decisions, modules) default to **stage** for human review. Policy per category can be changed in the manifest, and the stricter of intent-based and category-based routing wins.
- Review: `agent-memory review [--diff]`, `apply`, `reject`, `rebase` (re-plan after the target changed), `sweep` (expire staged proposals by TTL). Apply re-validates drift using whole-file pre-hashes (`proposal.PreHashes`), a compare-and-swap check.
- Dedup: Jaccard token similarity (>0.85) at *read* time to drop near-duplicate sections from a context pack; polarity/negation qualifiers are preserved so "do X" and "don't do X" are not merged. A flock-based lock file and atomic multi-file rollback protect writes.
- No LLM in the server; the agent does all the analysis (the README gives a bootstrap prompt for seeding memory from a codebase).

# Storage and retrieval
- Canonical files are markdown (byte-preserving edits, CRLF-normalised digests). A **SQLite FTS5 shadow index** (modernc.org/sqlite v1.34, so CGO-free) is rebuildable with `rebuild-index`; `bm25` ranking via FTS5 (`score: -5.47` appears in the README output).
- `memory.fetch_context` builds a **budgeted markdown context pack** (`--budget N` tokens), scoped by category, with match-any OR queries plus a stopword filter (README says the earlier AND behaviour had recall@5 of 0.07). Empty query returns a bootstrap pack. `digest` computes a SHA-256 Merkle root of active memory.
- Runtime: single static binary; no embeddings, no cloud. Branch-aware per the README (I did not read the code for it).

# MCP and other interfaces
- MCP via the official Go SDK `github.com/modelcontextprotocol/go-sdk` v1.6.1, **stdio** only (README: "exposes memory.fetch_context and memory.propose_update"; `memory.status` is third). Tools: `memory.fetch_context`, `memory.propose_update`, `memory.status`.
- CLI: `init`, `status`, `doctor`, `digest`, `fetch`, `mcp`, `propose` (same pipeline without MCP, `--apply` to land at once), `review`, `apply`, `reject`, `rebase`, `install <claude|cursor|agents|gemini>` (writes skill/rules and merges `.mcp.json`), `merge-driver --install` (git merge driver that unions by `@id`), `store add/list/rm`, `sync`, `rebuild-index`, `sweep`, `vtp ...`.
- Listed on the MCP Registry; npm wrapper `@xchucx/agent-memory`. No resources/prompts found.

# Isolation, sharing and review
- Isolation by repository: the server resolves its root from `--root`, then `$CLAUDE_PROJECT_DIR`, then cwd; the README warns that a user-scoped server with a fixed root leaks memory across projects, and `doctor` flags it. No per-agent separation inside a repo.
- Sharing via git (team merges handled by the section-aware merge driver); federation for read-only shared stores. Control-plane manifest is protected from direct modification (symlink/path-traversal checks).
- Human review is the headline feature: durable changes need an explicit `apply`.

# Compared with kbnook
It has, kbnook lacks:
- A staging area with diff review, `rebase` on drift, TTL sweep: durable memory never changes without approval.
- Secret/PII scanning on every write, with a rejection log.
- Section-level addressing (`@id`) with git merge driver for team edits; a token-budgeted context pack in one call.
- Read-time near-duplicate suppression; read-only federated stores pinned by commit; install adapters (Claude, Cursor, Gemini, AGENTS.md); `doctor` and `digest`.

kbnook has, it lacks:
- Remote-capable storage (S3) and Streamable HTTP; per-agent notebooks and shared notebooks in one server.
- Whole-note IDs as resources, links and backlinks, BM25F field weights, accent folding, citations, bounded paging.
- ADRs, index.md/log.md maintained by the server, status/stale_after, `note_edit`/`note_delete`, a CLI that mirrors every tool.
- Immediate, concurrent multi-writer safety via conditional writes, no lock file, no SQLite index to rebuild.

# Ideas for kbnook
1. **Secret scan on write**: reject or warn when a note body matches token/key patterns. Cost: a small regex/entropy set in `internal/notebook`; no ADR conflict and valuable once S3-shared notebooks exist.
2. **Optional review mode per notebook** (writes land in `proposed/` or as draft status until a human promotes them) for shared team notebooks. Cost: medium (state machine plus a CLI `note approve`); could reuse note `status: draft`, adding no tool (ADR 5) if approval is CLI-only. Would be a new ADR.
3. **Token-budget parameter on search** (`max_tokens`, trim snippets to fit): cheap extension of bounded output.
4. Not worth copying: Jaccard dedup at read time (kbnook's write-time duplicate hint is better placed), federation, VTP.

# Sources
- https://github.com/xChuCx/agent-memory (README.md, ROADMAP.md, docs/eval/retrieval.md, go.mod, internal/memory/routing.go, internal/memory/jaccard.go, internal/index; shallow clone at cb47941)
- https://pkg.go.dev/github.com/xChuCx/agent-memory (module path as named in the brief; content taken from the repo)
- https://api.github.com/repos/xChuCx/agent-memory (stars, licence, release)
