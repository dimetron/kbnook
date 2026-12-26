---
type: Reference
title: "agentmemory: hook-captured memory server on the iii engine with hybrid search"
description: "A TypeScript daemon (rohitg00/agentmemory) that captures agent activity through lifecycle hooks, consolidates it through four tiers with an optional LLM, and recalls by BM25 + vector + graph fusion over an MCP/REST surface, unlike kbnook's agent-curated markdown notes with no hooks, tiers or LLM."
tags: [agent-memory, graph, hooks, llm-extraction, mcp, research, typescript, vector]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:43Z }
stale_after: 2027-06-24T00:31:43Z
---

# Summary
- Identification: the repo is https://github.com/rohitg00/agentmemory (confirmed). Evidence: its `plugin/skills/` directory holds the skills named agentmemory-architecture, -hooks, -mcp-tools, -workspaces, -config, -agents, -rest-api, `remember`, `recall`, `lesson`, `handoff`, etc., and `agentmemory-architecture/SKILL.md` describes the iii engine; `package.json` names `@agentmemory/agentmemory`, depends on `iii-sdk` 0.25.1 and `@iii-dev/helpers`; the README lists `memory_save`, `memory_recall`, `memory_smart_search`. A fork (ericjuta/agentmemory) and unrelated repos with similar names exist; they are not this one.
- Licence Apache-2.0. Language TypeScript. About 31,100 stars (GitHub API, 2026-12-26). Latest release v0.9.40 (2026-12-23); last push 2026-12-25; repo created 2026-02-25. Maintainer: Rohit Ghumare (rohitg00). Site: agent-memory.dev.
- The "iii engine" is an external runtime binary (pinned v0.25.1; the CLI downloads and verifies it) on which agentmemory registers functions and HTTP triggers; a Worker Compose project is generated in the data directory, with the state worker (file-backed KV by default, Redis optional) and HTTP worker. I did not find the engine's own upstream repo in the files I read, so I cannot describe it beyond that role.
- It is a large system: the badge row claims 54 MCP tools, 12 hooks, 0 external DBs and 7,600+ tests (self-reported).

# Memory model
- Observation: a raw record of a hook event (prompt, tool name/input/output, final reply), stored per session (`mem:obs:<session>`). Stamped with an immutable `origin` channel (user, agent, tool, import, shared).
- Memory (`src/types.ts`): `type` (pattern, preference, architecture, bug, workflow, fact), `title`, `content`, `concepts`, `files`, `sessionIds`, `strength`, `version`, `recurrence`, `supersedes`, `relatedIds`, `parentId`, `sourceObservationIds`, `isLatest`, `forgetAfter`, optional image, `agentId`, `project`, `origin`.
- Four tiers (README): working (raw observations), episodic (session summaries), semantic (facts and patterns), procedural (workflows and decision patterns). Separate record kinds: lessons (confidence-weighted corrections, decayed unless reinforced), insights, slots (named structured memory blocks, optional flag), actions (work items with dependencies and a `memory_frontier` of unblocked ones), signals, leases, sentinels, routines, profiles.
- Relations: memory-to-memory `supersedes`, `extends`, `derives`, `contradicts`, `related`; plus a knowledge graph of extracted entities with BFS traversal (`memory_graph_query`, `memory_relations`).

# Write path
- Automatic: hooks (Claude Code SessionStart/End, UserPromptSubmit, PreToolUse, PostToolUse(+Failure), Stop, SubagentStart/Stop, Notification, TaskCompleted, PreCompact; plus native integrations for Pi, OMP, Hermes, OpenClaw, Cursor, Devin, others) post observations to the daemon. `<private>` blocks and common secret formats are redacted before storage. Failed posts go to a local spool (5 MiB / 7 days default).
- Explicit: `memory_save`, `memory_lesson_save` (saving the same text reinforces it), `memory_slot_*`, `memory_action_create`. `memory_save` reports an advisory `similarTo` when content resembles an existing memory.
- Consolidation: on when an LLM provider is configured (`AGENTMEMORY_LLM_PROVIDER`), otherwise capture, synthetic compression and BM25 still work with no model. LLM compression is opt-in (`AGENTMEMORY_AUTO_COMPRESS`). A key found in the environment is not used unless a provider is selected.
- Forgetting: TTL (`forgetAfter`), contradiction detection between memories of the same agent scope, importance eviction, Ebbinghaus-style decay with reinforcement on access; scheduled (`AUTO_FORGET_ENABLED`). Superseded versions leave the search indexes but the version chain stays in KV. Explicit deletion: `memory_governance_delete`.

# Storage and retrieval
- State: file-backed KV in the data directory (default, no database service) or Redis (`AGENTMEMORY_STATE_BACKEND=redis`); keys such as `mem:memories`, `mem:index:bm25`, `mem:graph:*`, `mem:team:<id>:*`, `mem:audit`. Changing backends does not migrate data.
- Ranking: "triple-stream" fusion by Reciprocal Rank Fusion (k=60): BM25 (stemmed, synonym expansion, Unicode scripts, optional CJK segmenters), vectors when an embedding provider is set (`EMBEDDING_PROVIDER=local` downloads a model once; Gemini and others available), and graph traversal when a usable graph index exists. With no key, results come from BM25. At most 3 observations per session are preferred in the first pass; saved memories are exempt. Optional reranking (`docs/reranking.md`).
- Self-reported benchmarks (README): a "175 of 200" HotpotQA supporting-sentence result at 400 tokens versus Mem0 at 145 (0.9.37 candidate, retrieval only); LongMemEval-S recall-all@5 84.7% against a grep baseline at 72.1%. I did not reproduce them.
- Runtime needs: Node, the iii engine binary (auto-installed), no external DB by default; LLM and embedding provider optional. Ports 3111 (REST, MCP HTTP), 3113 (viewer), 49134 (engine).

# MCP and other interfaces
- MCP tools (`src/mcp/tools-registry.ts`, 54 registered; default daemon advertises 48; `AGENTMEMORY_TOOLS=core` gives 9): `memory_save`, `memory_recall`, `memory_smart_search`, `memory_timeline`, `memory_file_history`, `memory_vision_search`, `memory_sessions`, `memory_commits`, `memory_commit_lookup`, `memory_lesson_save/recall/delete`, `memory_graph_query`, `memory_relations`, `memory_patterns`, `memory_crystallize`, `memory_consolidate`, `memory_reflect`, `memory_insight_list`, `memory_profile`, `memory_slot_create/append/get/list/replace/delete`, `memory_action_create/update`, `memory_frontier`, `memory_next`, `memory_checkpoint`, `memory_lease`, `memory_signal_send/read`, `memory_sentinel_create/trigger`, `memory_sketch_create/promote`, `memory_routine_run`, `memory_snapshot_create`, `memory_mesh_sync`, `memory_team_share`, `memory_team_feed`, `memory_facet_tag/query`, `memory_governance_delete`, `memory_audit`, `memory_verify`, `memory_heal`, `memory_diagnose`, `memory_export`, `memory_obsidian_export`, `memory_claude_bridge_sync`, `memory_compress_file`.
- Workspace MCP at `/agentmemory/workspace/mcp` with `workspace_save`, `workspace_search`, `workspace_get`, `workspace_forget`, `workspace_export`, `workspace_schedule`, `workspace_claim`, `workspace_check`, `workspace_renew`, `workspace_checkpoint`, `workspace_steer`, `workspace_ack`, `workspace_cancel`, `workspace_status`. Tools carry read-only/destructive/idempotent annotations.
- Transports: stdio bridge (`npx -y @agentmemory/mcp`) and Streamable HTTP at `/agentmemory/mcp` with a bearer secret. Resources such as `agentmemory://graph/stats`. Also a REST API, a viewer (12 tabs), CLI (`agentmemory status|doctor|capture|connect ...`), Obsidian and Claude MEMORY.md bridges, git snapshots.

# Isolation, sharing and review
- Personal scope filtered by `project` and `agentId` (shared or isolated mode). Workspaces: private and team scopes with per-principal tokens and per-operation team grants (`docs/workspaces.md`); the docs say project and agent filters narrow results but only workspace credentials enforce access. Leased jobs allow handoff between agents. Peer sync (`memory_mesh_sync`).
- Audit log (`mem:audit`, `memory_audit`), `memory_verify` for citation provenance back to source observations, versioned memories, git-style snapshots with rollback and diff. Human review is through the viewer and delete tools; there is no approval queue for writes. Skills tell agents to treat recalled memory as evidence, not instructions.

# Compared with kbnook
It has, kbnook lacks:
- Automatic capture by hooks; session summaries; handoff and recap skills.
- Four-tier consolidation, decay, TTL and contradiction-based forgetting; reinforcement counts; lessons with confidence.
- Hybrid BM25 + vector + graph retrieval with RRF; token-budgeted recall (`memory_recall token_budget`); progressive expansion (`expandIds`).
- Typed relations (supersedes, contradicts...), entity graph, work-item dependency tracking, team workspaces with grants, audit log, snapshots, redaction of secrets.

kbnook has, it lacks:
- Plain markdown OKF files a human edits, with stable path IDs and backlinks; no daemon, no engine binary, no Redis option, no model.
- Ten-tool surface (agentmemory: 48-54 plus 14 workspace tools), easier for a model to choose from; official Go SDK; single CGO-free binary.
- Optimistic concurrency, ADRs with supersession, server-maintained index and log, citations by byte range, notebook-level isolation as a first-class unit.
- Deterministic behaviour: no scheduled decay or contradiction logic that deletes things on a timer.

# Ideas for kbnook
1. Token-budgeted read: a `token_budget`/`max_chars` argument on `note_search` that packs the best hits and reports what was excluded (agentmemory's `excluded_by_budget`). Cost: small; fits the "bounded output" convention; no ADR conflict.
2. Advisory `similarTo` on write: kbnook already hints at duplicates; make sure it is returned by `note_write` as a structured field. Cost: none or small.
3. Secret redaction on write (`<private>` spans and common token patterns, such as agentmemory's hook filter). Cost: small, deterministic; touches write path only.
4. Tool tiers (`AGENTMEMORY_TOOLS=core`) are not needed at ten tools; do not adopt typed memory relations or TTL deletion (ADR 7; kbnook's `stale_after` is advisory by design).

# Sources
- https://github.com/rohitg00/agentmemory: README.md (hooks table, consolidation, search, key capabilities, storage backend, benchmarks sections), package.json, DESIGN.md, docs/workspaces.md, docs/upgrades/iii-0.25.md
- plugin/skills/agentmemory-architecture/SKILL.md, agentmemory-mcp-tools/SKILL.md, agentmemory-hooks/SKILL.md
- src/mcp/tools-registry.ts, src/mcp/workspace-tools.ts, src/state/schema.ts, src/types.ts
- https://api.github.com/repos/rohitg00/agentmemory and /releases/latest; GitHub repository search for "agentmemory iii"
