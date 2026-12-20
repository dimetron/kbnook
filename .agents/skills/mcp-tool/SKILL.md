---
name: mcp-tool
description: Add or change an MCP tool, resource or prompt on the kbnook server. Use when the MCP surface changes - a new tool, a changed argument or output, a renamed or removed tool.
---

# MCP tool

The handler is a thin adapter. Domain behaviour lives in `internal/notebook`; `internal/mcpserver` translates arguments in and results out.

## Steps

1. **Design the contract first**, as the calling model sees it: name, description, input struct, output struct, annotations. Read the existing tools in `internal/mcpserver` and match their vocabulary and argument names (`notebook` is `notebook` everywhere).
   Done when a model reading only the name, description and schema could call the tool correctly and knows when to prefer it over its neighbours.

2. **Add the domain operation** in `internal/notebook` if it does not exist, with its own table-driven test against a real store.
   Done when the operation is callable and tested with no MCP import in sight.

3. **Write the failing protocol test** in `internal/mcpserver`, using the in-memory client below: one case per behaviour, including each tool error the handler can return.
   Done when the test is red for the right reason (tool missing or behaviour wrong, not a compile error elsewhere).

4. **Register the tool** with `mcp.AddTool` in the file for its group (`notebooks.go`, `notes.go`, `adrs.go`), wired from that group's `register` function.
   Done when the test is green.

5. **Mirror it as a shell command** in `internal/cli` (`commands.go`, registered in `Run` and listed in `usage`): the same service call, flags named after the arguments, `--json` output with the tool result's field names, and a case in `cli_test.go`.
   Done when `kbnook <noun> <verb>` does what the tool does.

6. **Verify over stdio** with the `mcp-verify` skill, then run the gate from `AGENTS.md`.
   Done when the tool appears in `tools/list` with the schema you designed, a real call returns the expected result, and the gate passes.

## Contract rules

- **Description is a prompt.** First sentence: what the tool does. Then: when to use it, what it returns, and what to call next when that is non-obvious. State units, formats and limits.
- **Input struct**: `json` tags in snake_case; a `jsonschema:"..."` tag on every field describing it for the model. A field without `omitempty` is required; optional fields use `omitempty` and document their default.
- **Output struct**: return IDs the model needs for the next call, and counts or `next_cursor` on anything listable. The SDK fills `structuredContent` and a JSON text block from it.
- **Errors**: return a Go `error`; the SDK turns it into an `isError` result. Map domain sentinels to messages that name the bad argument and the fix: `notebook "nb_x" not found; call notebook_list to see valid IDs`. Unexpected errors are logged with `slog` and returned as a short generic message.
- **Annotations**: set `ReadOnlyHint`, `IdempotentHint`, `DestructiveHint` to match what the handler does. `DestructiveHint` and `OpenWorldHint` are `*bool` defaulting to true, so set them to false explicitly on non-destructive, closed-world writes.
- **Changing a shipped tool**: adding an optional argument or an output field is compatible. A rename, removal, or new required argument breaks clients; say so in the commit message.

## Shape

```go
type noteSearchInput struct {
	NotebookID string `json:"notebook_id" jsonschema:"ID of the notebook to search, from notebook_list"`
	Query      string `json:"query" jsonschema:"full-text query; plain words, quoted phrases allowed"`
	Limit      int    `json:"limit,omitempty" jsonschema:"max hits to return, default 10, max 50"`
	Cursor     string `json:"cursor,omitempty" jsonschema:"next_cursor from a previous call"`
}

type noteSearchOutput struct {
	Hits       []noteHit `json:"hits"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

func (h *handlers) noteSearch(ctx context.Context, _ *mcp.CallToolRequest, in noteSearchInput) (*mcp.CallToolResult, noteSearchOutput, error) {
	// call h.svc, map errors, return (nil, out, nil)
}

mcp.AddTool(s, &mcp.Tool{
	Name:        "note_search",
	Description: "...",
	Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)},
}, h.noteSearch)
```

## Protocol test

```go
func connect(t *testing.T, s *mcp.Server) *mcp.ClientSession {
	t.Helper()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(t.Context(), st, nil) // server connects first
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "note_search", Arguments: map[string]any{"notebook_id": id, "query": "x"}})
```

`err` is a protocol failure; a tool failure arrives as `res.IsError` with the message in `res.Content`. Assert on `res.StructuredContent` for success and on the message text for tool errors.

Resources (`s.AddResource`, `s.AddResourceTemplate`) and prompts (`s.AddPrompt`) follow the same steps; check their signatures with `go doc` for the pinned SDK version.
