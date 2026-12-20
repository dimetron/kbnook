---
type: ADR
title: Give each agent its own notebook as its memory
description: "Every MCP session has a default notebook, and every tool uses it when the `notebook` argument is omitted."
tags: [adr]
status: stable
generated: { by: claude-code/fable-5.2, at: 2026-12-20T18:28:22Z }
adr_status: accepted
---

# Context

The server should work as long-term memory for agents, with each agent using its own notebook, while notebooks also serve as shared wikis. If the notebook were a required argument, every agent would have to be told its name and could write into the wrong one by mistake. xray-memory avoids that failure by giving write tools no target argument at all, at the price of one memory space per server.

# Decision

Every MCP session has a default notebook, and every tool uses it when the `notebook` argument is omitted.

- On stdio the default comes from `--notebook` or `KBNOOK_NOTEBOOK`, so each agent's MCP configuration names its notebook.
- On Streamable HTTP the URL names it: `/mcp/<notebook>`. `/mcp` alone uses the server's default. One server process serves any number of agents.
- The session's own notebook is created on first use. Any other notebook must be created with `notebook_create` before it can be written, so a typo cannot silently start a new namespace.
- The server instructions sent at initialization tell the agent which notebook is its own and how to use it as memory: read the index or search at the start of a task, write focused notes with descriptions, set `stale_after` on facts that expire.
- Notes carry OKF's `stale_after`. A note past it is flagged `stale` in every result and is never deleted by the server.

Notebooks isolate data, not principals. An agent may read or write another notebook by naming it. Access to the server as a whole is guarded on HTTP by an optional shared bearer token (`KBNOOK_TOKEN`); on stdio the caller is the local user.

# Consequences

- An agent needs no instructions beyond its MCP configuration to keep private memory, and two agents never collide by default.
- Shared knowledge is an explicit act: create a notebook and name it in the call.
- A deployment that must keep agents from reading each other's notebooks needs one server per trust domain, or per-notebook authorization, which is not built.
- There is no expiry sweep and no automatic consolidation of memory; the agent curates its notebook, guided by the `stale` flag and the log.
