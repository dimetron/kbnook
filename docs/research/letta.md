---
type: Reference
title: "Letta (formerly MemGPT): stateful agents that edit their own memory"
description: "An agent harness where the agent itself rewrites in-context memory blocks (now git-backed markdown files) and background \"reflection\" agents consolidate them, which is close to kbnook's files but puts the memory inside an LLM harness."
tags: [agent-memory, markdown, python, research, self-editing, typescript]
generated: { by: claude-code/opus-5.5, at: 2026-12-26T00:31:44Z }
stale_after: 2027-06-24T00:31:44Z
---

# Summary
- Repos: https://github.com/letta-ai/letta (Apache-2.0, 25.8k stars as checked 2026-12-26) and https://github.com/letta-ai/letta-code (Apache-2.0, TypeScript, about 4.1k stars, v0.34.122 released 2026-12-25, last push 2026-12-25). Maintainer: Letta (the MemGPT research group's company).
- Important: `letta-ai/letta` `main` is now only a landing page (last commit 2026-10-18). Its AGENTS.md says the old Python V1 server lives on the `archive` branch, is unsupported, and that current Letta source is `letta-ai/letta-code` (agent harness, TUI, "App Server" run by `letta server`, channels, desktop/web runtime). The README and AGENTS.md ask people not to use the archive for comparisons or research. I read the archive branch only to describe the historical V1 design, labelled below; current-behaviour claims come from letta-code.
- Letta is a harness for long-lived agents with identity and memory, not a memory library you call from another agent.

# Memory model
Current (letta-code, "MemFS v2"):
- Memory is a git-tracked directory of markdown files (`$MEMORY_DIR`). Root `MEMORY.md` is a frontmatter-free index; every other root `.md` file is "core memory" with exactly `name` and `description` frontmatter and is compiled into the system prompt. A child directory counts as memory only if it has its own `MEMORY.md` index. `skills/` holds procedural memory (agent-owned skills). Other markdown is "external memory", outside the prompt.
- Relations: ordinary relative markdown links from `MEMORY.md` files ("references as synapses") are the discovery graph. Untyped, like kbnook.
- Recall memory: full message history of all conversations, stored automatically and immutable, searched by a "recall" subagent that forks the parent conversation.
- Shared memory: separate git repos mounted into several agents.
- Constraints (`src/memory-constraints.ts`, `memory-frontmatter.ts`): max depth, per-file and total character limits, read-only files; the agent cannot set protected fields such as `read_only`.
Historical V1 (archive branch): core memory "blocks" (label, value, character `limit`, `read_only`), archival memory (embedding passages with tags) and recall memory; tools `core_memory_append`, `core_memory_replace`, `memory_replace/insert/rethink/apply_patch`, `archival_memory_insert`, `archival_memory_search`, `conversation_search`.

# Write path
- The primary agent edits its own memory files with ordinary file tools or a memory tool; edits take effect on the next prompt recompile, not in the current turn (stated in `letta_root_memfs.md`). Changes must be committed in the memory git repo.
- Sleep-time / "dreaming": a background reflection subagent (`subagents/builtin/reflection-v2.md`) reads recent transcripts and updates memory and skills, then commits with a trailer. Trigger settings: `off`, `step-count` or `compaction-event` (`reflection-settings.ts`); `/sleeptime` configures it, `/dream` and `/reflect` run it manually; merge mode `auto` or `explicit`. Its prompt ranks candidates: mistakes and corrections, preferences, new facts, contradictions, reusable procedures; skips ephemeral state; converts relative dates; "if nothing survives, make no changes".
- In V1 the sleep-time agent was a second agent in a "sleeptime" group sharing the primary agent's blocks.
- Dedup and forgetting are done by the LLM rewriting files; no automatic expiry.

# Storage and retrieval
- Current: local git repo of markdown (MemFS) projected from Letta Cloud or a local backend (`letta backend local|cloud`); `letta server` is the self-host App Server. Core memory is always in context; everything else is found by filesystem tools (grep, read) following the index files, and message history via the recall subagent. I did not find embedding search over memory files in letta-code; V1 archival memory used vector passages in a SQL database (not re-verified here).
- Needs an LLM to run at all; no separate embedding model is required for MemFS.

# MCP and other interfaces
- letta-code is an MCP client (`src/mcp-client.ts`); I did not find memory exposed as an MCP server. Interfaces: CLI/TUI `letta`, `letta server`, browser chat.letta.com, Slack/Telegram/Discord channels, Letta Agent SDK (TypeScript), hooks, cron schedules, skills, subagents.
- Slash commands: `/sleeptime`, `/doctor`, `/palace` (view memory), `/search`, `/memory-repository set <git url>`.

# Isolation, sharing and review
- One memory repo per `agent_id`; shared memory repos can be attached to several agents (read-only or read/write; the harness pushes committed changes after each turn). Git gives history and revert. `/doctor` flags oversized system prompts. Workspace trust gates hooks and permissions. Cloud login for remote computers and secrets. Secrets must not be stored in memory files.
- Human review: via git history of the memory repo; no approval queue found.

# Compared with kbnook
It has, kbnook lacks:
- Always-in-context core memory (a size-limited slice compiled into the system prompt) separate from searchable external memory.
- Background consolidation agent with explicit triggers, plus skills as procedural memory.
- Git history and sync to a remote repo; shared multi-agent repos; message-history recall.
- Hard limits on file size and tree depth.
kbnook has, it lacks:
- A server usable by any MCP client; Letta memory is bound to the Letta harness.
- BM25F search with citations; the agent must navigate by index and grep.
- ADR notes, server-maintained log, optimistic concurrency and S3 backing; no LLM needed at all.

# Ideas for kbnook
1. Index-first retrieval guidance: Letta requires a frontmatter-free `MEMORY.md` index per directory and tells the agent to read it first. kbnook already maintains `index.md`; add an instruction line telling agents to read it at session start, or a `notebook://<name>/index` resource pinned in server instructions. Cost: text. No ADR change.
2. Caller-side "reflection" prompt: publish an MCP prompt (e.g. `notebook_reflect`) that carries Letta's ranking (corrections > preferences > facts > contradictions > procedures, skip ephemeral, absolute dates, change nothing if nothing survives) for the agent to run at session end using existing tools. LLM work stays in the agent; no server change beyond a prompt. If sampling is available, a client could run it unattended.
3. Size limits as optional notebook policy (max note bytes, max notes) enforced in `note_write` with an actionable error. Cost: small config; touches the "bounded output" convention, maybe a short ADR.
4. Mark a small set of notes as `pinned: true` so `notebook_list`/server instructions can return them for in-context loading. Cost: one frontmatter field; no new tool if included in the existing list output.

# Sources
- https://github.com/letta-ai/letta (README.md, AGENTS.md; `archive` branch `letta/functions/function_sets/base.py`, `letta/groups/helpers.py`)
- https://github.com/letta-ai/letta-code (README.md)
- https://github.com/letta-ai/letta-code/blob/main/src/agent/prompts/letta_root_memfs.md
- https://github.com/letta-ai/letta-code/blob/main/src/agent/subagents/builtin/reflection-v2.md and recall.md
- https://github.com/letta-ai/letta-code/blob/main/src/reflection-settings.ts, src/memory-constraints.ts, src/memory-frontmatter.ts
- https://api.github.com/repos/letta-ai/letta, https://api.github.com/repos/letta-ai/letta-code (stars, releases)
- Not read: docs.letta.com pages.
