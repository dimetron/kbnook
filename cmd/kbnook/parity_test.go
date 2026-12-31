package main

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/cli"
	"github.com/dimetron/kbnook/internal/mcpserver"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// TestToolsAndCommandsAgree holds ADR 8: each tool's command, run with
// --json, prints what the tool returns. The same steps run over MCP on one
// store and as commands on another, and every result must match field for
// field, apart from values that depend on the moment or the caller.
func TestToolsAndCommandsAgree(t *testing.T) {
	const def = notebook.NotebookID("mine")
	cs := parityClient(t, def)
	sh := parityShell(t, def)

	steps := []struct {
		tool string
		args map[string]any
		cmd  []string
	}{
		{"notebook_create", map[string]any{"id": "shared", "title": "Shared", "description": "team notes"},
			[]string{"notebook", "create", "shared", "--title", "Shared", "--description", "team notes"}},
		{"notebook_list", map[string]any{},
			[]string{"notebook", "list"}},
		{"note_write", map[string]any{"id": "services/gateway", "body": "# Gateway\nRoutes requests. See [billing](/services/billing.md).\n", "description": "The gateway service.", "tags": []string{"svc", "edge"}, "stale_after": "30d"},
			[]string{"note", "write", "services/gateway", "--body", "# Gateway\nRoutes requests. See [billing](/services/billing.md).\n", "--description", "The gateway service.", "--tags", "svc,edge", "--stale-after", "30d"}},
		{"note_write", map[string]any{"id": "services/gateway-notes", "title": "Gateway notes", "body": "More on the gateway.\n", "description": "The gateway service, more."},
			[]string{"note", "write", "services/gateway-notes", "--title", "Gateway notes", "--body", "More on the gateway.\n", "--description", "The gateway service, more."}},
		{"note_write", map[string]any{"id": "services/gateway", "status": "draft"},
			[]string{"note", "write", "services/gateway", "--status", "draft"}},
		{"note_write", map[string]any{"notebook": "shared", "id": "billing", "body": "Billing retries a charge; the gateway calls it.\n"},
			[]string{"note", "write", "billing", "--notebook", "shared", "--body", "Billing retries a charge; the gateway calls it.\n"}},
		{"note_read", map[string]any{"id": "services/gateway"},
			[]string{"note", "read", "services/gateway"}},
		{"note_read", map[string]any{"id": "index"},
			[]string{"note", "read", "index"}},
		{"note_edit", map[string]any{"id": "services/gateway", "old_text": "Routes requests.", "new_text": "Routes every request."},
			[]string{"note", "edit", "services/gateway", "--old", "Routes requests.", "--new", "Routes every request."}},
		{"note_edit", map[string]any{"id": "services/gateway", "new_text": "Appended.\n"},
			[]string{"note", "edit", "services/gateway", "--new", "Appended.\n"}},
		{"note_list", map[string]any{"prefix": "services/", "limit": 1},
			[]string{"note", "list", "--prefix", "services/", "--limit", "1"}},
		{"note_list", map[string]any{"tag": "edge"},
			[]string{"note", "list", "--tag", "edge"}},
		{"note_search", map[string]any{"query": "gateway"},
			[]string{"note", "search", "gateway"}},
		{"note_search", map[string]any{"query": "gateway zebra migration"},
			[]string{"note", "search", "gateway zebra migration"}},
		{"note_search", map[string]any{"query": "zebra"},
			[]string{"note", "search", "zebra"}},
		{"note_search", map[string]any{"query": "gateway", "notebooks": []string{"mine", "shared"}},
			[]string{"note", "search", "gateway", "--notebooks", "mine,shared"}},
		{"adr_create", map[string]any{"title": "Use plain files", "context": "We need storage.", "decision": "Store notes as files.", "consequences": "No database."},
			[]string{"adr", "create", "Use", "plain", "files", "--context", "We need storage.", "--decision", "Store notes as files.", "--consequences", "No database."}},
		{"adr_create", map[string]any{"title": "Use a bucket", "decision": "Store notes in S3.", "status": "accepted", "supersedes": []string{"1"}},
			[]string{"adr", "create", "Use", "a", "bucket", "--decision", "Store notes in S3.", "--status", "accepted", "--supersedes", "1"}},
		{"adr_update", map[string]any{"adr": "2", "status": "deprecated", "summary": "moved on"},
			[]string{"adr", "update", "2", "deprecated", "--summary", "moved on"}},
		{"note_list", map[string]any{"type": "ADR"},
			[]string{"note", "list", "--type", "ADR"}},
		{"note_list", map[string]any{"linked_to": "adr/0001-use-plain-files"},
			[]string{"note", "list", "--linked-to", "adr/0001-use-plain-files"}},
		{"note_read", map[string]any{"id": "services/gateway"},
			[]string{"note", "read", "services/gateway"}},
		{"note_delete", map[string]any{"id": "services/gateway-notes", "summary": "merged"},
			[]string{"note", "delete", "services/gateway-notes", "--summary", "merged"}},
	}
	for _, s := range steps {
		got := parityCall(t, cs, s.tool, s.args)
		want := sh(append(s.cmd, "--json")...)
		if !reflect.DeepEqual(mask(got), mask(want)) {
			g, _ := json.MarshalIndent(mask(got), "", "  ")
			w, _ := json.MarshalIndent(mask(want), "", "  ")
			t.Errorf("%s and 'kbnook %s --json' disagree\ntool:    %s\ncommand: %s", s.tool, strings.Join(s.cmd[:2], " "), g, w)
		}
	}
}

// volatile are fields whose values depend on the time of the call or on
// who made it, which differ between the two runs by design.
var volatile = map[string]bool{"version": true, "updated_at": true, "updated_by": true, "created_at": true, "stale_after": true, "replaced_at": true}

// mask replaces volatile values so results compare by shape and content.
// The log's body names the actor and is masked whole.
func mask(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			if volatile[k] {
				out[k] = "*"
			} else {
				out[k] = mask(e)
			}
		}
		if out["id"] == "log" {
			out["body"] = "*"
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = mask(e)
		}
		return out
	}
	return v
}

func parityClient(t *testing.T, def notebook.NotebookID) *mcp.ClientSession {
	t.Helper()
	st, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := mcpserver.New(notebook.NewService(st), mcpserver.Config{Version: "test", DefaultNotebook: def})
	server, client := mcp.NewInMemoryTransports()
	ss, err := s.Connect(t.Context(), server, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "parity", Version: "1"}, nil).Connect(t.Context(), client, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func parityCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) any {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if res.IsError {
		t.Fatalf("%s(%v): tool error: %v", tool, args, res.Content)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// parityShell returns a function that runs a command line on its own
// store and decodes the JSON it prints.
func parityShell(t *testing.T, def notebook.NotebookID) func(args ...string) any {
	dir := t.TempDir()
	return func(args ...string) any {
		t.Helper()
		var stdout, stderr bytes.Buffer
		err := cli.Run(t.Context(), cli.Config{
			Open: func(context.Context) (*notebook.Service, error) {
				st, err := store.OpenFS(dir)
				if err != nil {
					return nil, err
				}
				return notebook.NewService(st), nil
			},
			DefaultNotebook: def,
			Actor:           "human:test",
			Version:         "test",
			Stdin:           strings.NewReader(""),
			Stdout:          &stdout,
			Stderr:          &stderr,
		}, args)
		if err != nil {
			t.Fatalf("kbnook %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
		}
		var out any
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatalf("kbnook %s printed %q: %v", strings.Join(args, " "), stdout.String(), err)
		}
		return out
	}
}
