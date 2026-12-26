---
type: Reference
title: "claude-mem: hook-captured session observations with progressive-disclosure search"
description: "A TypeScript plugin and local worker that records everything an agent does through lifecycle hooks, has a second LLM compress it into observations, and serves them from SQLite by a three-step index/timeline/details search, unlike kbnook's agent-written notes with no hooks and no LLM."
tags: [agent-memory, hooks, llm-extraction, mcp, research, sqlite, typescript]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Repo: https://github.com/thedotmack/claude-mem. Licence Apache-2.0 (the repo documents an "open/commercial boundary" in docs/ip-boundary.md). Language TypeScript (Bun worker, Node 20/22 CLI). About 124,000 stars (GitHub API, 2026-12-26). Latest release v17.20.8 (2026-12-25); repo created 2025-08-31. Maintainer: Alex Newman (@thedotmack).
- A "second agent" (the observer) watches an agent's tool calls through hooks, writes short typed observations and a session summary, and the next session starts with a compact index of them. Works with Claude Code, Codex, Cursor, OpenCode and others through per-agent adapters.
- Correction to the brief: Chroma is gone. Release 17.5.0 (2026-12-14) replaced the Python Chroma sidecar with a local multilingual embedding model whose index lives in claude-mem's own SQLite database; remote Chroma is no longer supported (docs/CHANGELOG.md).
- The repo also carries a commercial layer (CMEM Pro, Cloud Sync at $12/month per the README, TeamBrain shared workspaces, a "My Work" dashboard, usage analytics on by default, and a community token the README mentions). None of that is needed for local use; the README says memory stays in `~/.claude-mem` unless Cloud Sync is turned on.

# Memory model
- Unit: an observation, one per significant action or finding, with a type, title, narrative, facts, concepts, files read/modified, project, session, timestamps and a stable numeric ID. Each session also gets a summary. Explicit notes saved through `save_memory` are stored alongside.
- Types (plugin/modes/code.json): bugfix, feature, refactor, change, discovery, decision, security_alert, security_note, sensitive. Modes (`code`, `code--chill`, `code--<lang>`, an email-investigation mode) change what is recorded and the language.
- Relations: none typed. Observations link to sessions and projects, and cite each other through IDs and the timeline view (chronological neighbours); there is no entity graph. Other tables: transcript segments, tool uses, work state, review cards, "corpora" built from observations for Q&A.
- Metadata: project, platform source, optional caller metadata on explicit saves; "needle" observation types are flagged for awareness pushes. No confidence or expiry field found.

# Write path
- Automatic. Hooks in the agent (Claude Code: Setup, SessionStart, UserPromptSubmit, PreToolUse, PostToolUse, PostToolUseFailure, Stop, SubagentStop, SessionEnd, from plugin/hooks/hooks.json) each run `claude-mem hook <agent> <event>`, which posts to a local HTTP worker. The worker queues the tool activity for the observer, an LLM (Claude via the Agent SDK `ClaudeProvider`, OpenRouter and other providers) that emits observations and an end-of-session summary.
- Explicit saves: the `save_memory` MCP tool ("durable note, decision, correction or handoff"; its description says to search for duplicates first).
- Privacy: `<private>` blocks are stripped from prompts, tool inputs and results before storage and search (README). Explicit saves keep text as sent on the local worker.
- Dedup: a per-project IDF model supports near-duplicate detection and merging at insert time (`src/services/sqlite/dedup-store.ts`, "Tier-0 merge"); an opt-in dedup scan rebuilds it. Forgetting: I found no expiry or decay in the files I read; deletion exists through the viewer and API (not verified in detail).
- Injection: at SessionStart the worker builds a compact index of recent observations for the project (`src/services/context/`), with a token-cost header. Injection starts on the second session in a project.

# Storage and retrieval
- SQLite at `~/.claude-mem/claude-mem.db` (sessions, observations, summaries, transcript archive, tool uses, FTS). Since 17.5.0 the semantic index is in the same database, built with a local ~200 MB multilingual model that runs in its own process and exits after five minutes idle; the first search downloads it and indexes history in the background. "Search by meaning" can be turned off, leaving keyword search. There is also a Postgres storage module (`src/storage/postgres/`) for a server runtime.
- Ranking: hybrid of keyword (FTS) and vector results, plus a substring index and project scoping (`src/services/worker/search/SearchOrchestrator.ts`; the docs page "Search Architecture" describes hybrid search; I did not read the fusion code).
- Progressive disclosure: `search` returns an index of IDs (README: about 50-100 tokens a row, self-reported) and `get_observations` returns full records (about 500-1,000 tokens each, self-reported).
- Runtime needs: Bun (auto-installed), Node, an LLM for the observer (a model call per batch of activity, so ongoing token cost), optional local embedding model. No CGO concerns for the user (bundled SQLite).

# MCP and other interfaces
- MCP server (`src/servers/mcp-server.ts`), stdio via `npx -y claude-mem mcp`, or hosted Streamable HTTP at cmem.ai with OAuth 2.1 (README). Tools registered in that file: `search`, `timeline`, `get_observations`, `save_memory`, `dumb_search`, `smart_search`, `smart_unfold`, `smart_outline` (tree-sitter code navigation), `get_tool_uses`, `get_transcript_segment`, `reobserve_transcript`, `save_meta_observation`, `work_state_read`, `work_state_write`, `top_of_mind`, `top_of_mind_mark`, `get_review_stack`, `import_review_cards`, `team_brief`, `team_search`, `session_start_context`, `observation_add`, `observation_record_event`, `observation_search`, `observation_context`, `observation_generation_status`, `build_corpus`, `list_corpora`, `prime_corpus`, `query_corpus`, `rebuild_corpus`, `reprime_corpus`, `repo_index_trace`, `important_workflow`. The README documents three as the core workflow.
- Also: the `claude-mem` CLI (`install`, `start`, `status`, `search`, `doctor`, `cleanup`), an HTTP worker API (default port 37777), a web viewer at `/viewer`, the mem-search skill, a hosted MCP at cmem.ai, SDK package on npm.

# Isolation, sharing and review
- Per project (project name, with an excluded-projects setting) and per machine; one worker can serve several agent hosts, tagged by platform source. Sharing: optional Cloud Sync and TeamBrain (paid/hosted); the local-only default has no auth beyond loopback.
- History: observations are append-style records with IDs you can cite; the viewer lets a human browse and delete. "My Rules" lets a person approve or reject rules the system suggests from their behaviour, a human-review step for derived rules, not for observations.

# Compared with kbnook
It has, kbnook lacks:
- Zero-effort capture: hooks record work without the agent deciding anything; session summaries; start-of-session injection of an index.
- Embedding-based (local model) plus keyword search; multilingual retrieval.
- Progressive-disclosure tools (index, timeline, details), code outline tools, cloud sync and team features, a web viewer, many agent adapters.
- Privacy tag stripping for secrets.

kbnook has, it lacks:
- Deliberate, curated memory: an agent states a decision once and edits it in place, so notes stay current instead of accumulating per-action records.
- No LLM spend, no background worker, no model download; deterministic BM25F with citations; CGO-free single binary.
- Human-readable OKF files, backlinks, ADRs with supersession, index.md/log.md, optimistic concurrency, S3 storage, stdio plus HTTP with the official SDK.
- Status and staleness on notes; named shared notebooks.

# Ideas for kbnook
1. A compact-index-first read path: `note_list`/`note_search` already return short rows; document the three-step pattern (search, then read) in the server instructions and add an optional `timeline`-like sort by `updated_at` on `note_list`. Cost: small; no ADR change (ADR 5 keeps ten tools).
2. Session-start priming through a client hook that runs a kbnook CLI command (`kbnook note list --recent`) to print an index. Cost: a documented hook snippet plus maybe a `--format compact` flag; no server change.
3. Strip `<private>...</private>` spans from note bodies on write. Cost: small, deterministic, no LLM; prevents secrets entering a shared notebook. Touches the write path in `internal/notebook` only.
4. Not recommended: LLM observer and embeddings (ADR 4); the maintenance and token cost are the opposite of kbnook's design.

# Sources
- https://github.com/thedotmack/claude-mem: README.md, docs/CHANGELOG.md (17.5.0 entry), plugin/hooks/hooks.json, plugin/modes/code.json, src/servers/mcp-server.ts, src/services/sqlite/dedup-store.ts, src/services/sqlite/ and src/services/worker/search/ (directory listings), src/storage/postgres/ (listing)
- https://api.github.com/repos/thedotmack/claude-mem and /releases/latest
- Not read: docs.claude-mem.ai pages (blocked/not fetched); fusion and decay details are unverified.
