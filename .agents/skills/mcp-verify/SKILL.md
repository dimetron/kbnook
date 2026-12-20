---
name: mcp-verify
description: Exercise the built kbnook binary over the real MCP stdio protocol. Use after changing the MCP surface, transports or startup wiring, or when a client reports the server misbehaving.
---

# MCP verify

In-memory tests prove the handlers; this proves the binary: flags, wiring, the stdio stream, the schemas a client actually receives.

## Steps

1. **Build** into a scratch path: `go build -o "$TMPDIR/kbnook" ./cmd/kbnook`.

2. **List**: `.agents/skills/mcp-verify/smoke.sh "$TMPDIR/kbnook"`.
   Done when stdout is exactly two JSON lines (the `initialize` result and the `tools/list` result) and every tool you expect is listed with the schema you intended. Any other line on stdout is a bug: something is logging to the protocol stream.

3. **Call** each tool you changed, once with valid arguments and once with an invalid one:
   `.agents/skills/mcp-verify/smoke.sh "$TMPDIR/kbnook" note_search '{"notebook_id":"nb_1","query":"x"}'`
   Done when the valid call returns `structuredContent` with the expected data, and the invalid call returns `"isError":true` with a message that tells a model how to fix the call.

4. **Report** the commands run and the result lines observed.

Arguments after the binary path and before the tool name go to the server, so pass a throwaway data directory: `smoke.sh "$TMPDIR/kbnook" --data "$(mktemp -d)" -- note_search '{...}'`.

## Reading failures

- **No output, non-zero exit**: the server died at startup; stderr has the reason.
- **Unknown argument rejected**: inferred schemas set `additionalProperties: false`, so a misspelled argument name fails validation before the handler runs.
- **`initialize` succeeds with a different `protocolVersion`**: version negotiation, not a failure.

For interactive poking, `npx @modelcontextprotocol/inspector "$TMPDIR/kbnook"` opens a UI on the same binary.
