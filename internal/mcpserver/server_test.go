package mcpserver_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/mcpserver"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

func newService(t *testing.T) *notebook.Service {
	t.Helper()
	st, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return notebook.NewService(st)
}

// connect returns a client session on a server whose own notebook is def.
func connect(t *testing.T, svc *notebook.Service, def notebook.NotebookID) *mcp.ClientSession {
	t.Helper()
	s := mcpserver.New(svc, mcpserver.Config{Version: "test", DefaultNotebook: def})
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(t.Context(), st, nil) // server connects first
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test agent", Version: "1.2"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

type args = map[string]any

// call invokes a tool and decodes its structured result, failing the test
// on a protocol error or a tool error.
func call(t *testing.T, cs *mcp.ClientSession, tool string, a args) map[string]any {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: a})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", tool, err)
	}
	if res.IsError {
		t.Fatalf("%s(%v): tool error: %s", tool, a, text(res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: structured content is not an object: %s", tool, raw)
	}
	return out
}

// callErr invokes a tool that must fail and returns the message the model
// would read.
func callErr(t *testing.T, cs *mcp.ClientSession, tool string, a args) string {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: a})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", tool, err)
	}
	if !res.IsError {
		t.Fatalf("%s(%v) succeeded, want a tool error; got %s", tool, a, text(res))
	}
	return text(res)
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestToolsAreListedWithTruthfulAnnotations(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	readOnly := map[string]bool{
		"notebook_list": true, "note_read": true, "note_list": true, "note_search": true,
		"notebook_create": false, "note_write": false, "note_edit": false, "note_delete": false,
		"adr_create": false, "adr_update": false,
	}
	if len(res.Tools) != len(readOnly) {
		t.Errorf("server lists %d tools, want %d", len(res.Tools), len(readOnly))
	}
	for _, tool := range res.Tools {
		want, known := readOnly[tool.Name]
		if !known {
			t.Errorf("unexpected tool %q", tool.Name)
			continue
		}
		if tool.Annotations == nil || tool.Annotations.ReadOnlyHint != want {
			t.Errorf("%s: ReadOnlyHint = %+v, want %v", tool.Name, tool.Annotations, want)
		}
		if tool.Description == "" {
			t.Errorf("%s has no description", tool.Name)
		}
	}
}

// A search says when its result may not answer the query, so that
// the model rephrases instead of settling for notes that share a word.
func TestSearchSaysWhenItIsWeak(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	for _, id := range []string{"billing", "billing-errors"} {
		call(t, cs, "note_write", args{"id": id, "body": "Billing retries a failed charge.\n"})
	}
	for _, tc := range []struct {
		name  string
		in    args
		weak  bool
		empty bool
	}{
		{"an answer", args{"query": "billing"}, false, false},
		{"one shared word out of three", args{"query": "failed kubernetes upgrade"}, true, false},
		{"nothing found", args{"query": "zebra"}, true, true},
		{"a later page is not judged", args{"query": "failed kubernetes upgrade", "limit": 1, "cursor": "1"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := call(t, cs, "note_search", tc.in)
			if weak := out["weak"] == true; weak != tc.weak {
				t.Errorf("weak = %v, want %v; hits = %v", weak, tc.weak, out["hits"])
			}
			if empty := len(out["hits"].([]any)) == 0; empty != tc.empty {
				t.Errorf("hits = %v, want empty: %v", out["hits"], tc.empty)
			}
		})
	}
}

func TestNoteLifecycleOverMCP(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")

	created := call(t, cs, "note_write", args{
		"id": "projects/kbnook", "body": "# KBnoOK\n\nA Go MCP server for notebooks.\n",
		"description": "What kbnook is.", "tags": []string{"go"}, "stale_after": "30d",
	})
	if created["created"] != true || created["notebook"] != "agent-a" || created["title"] != "KBnoOK" {
		t.Errorf("note_write = %v; want created in agent-a with the title from the heading", created)
	}
	if created["updated_by"] != "test-agent/1.2" {
		t.Errorf("updated_by = %v, want the client's name and version as an OKF actor", created["updated_by"])
	}
	if created["stale"] != false || created["stale_after"] == nil {
		t.Errorf("stale = %v, stale_after = %v; want a future expiry", created["stale"], created["stale_after"])
	}

	call(t, cs, "note_edit", args{"id": "projects/kbnook", "old_text": "Go MCP server", "new_text": "Go MCP knowledge server"})
	call(t, cs, "note_edit", args{"id": "projects/kbnook", "new_text": "Appended line.\n"})

	read := call(t, cs, "note_read", args{"id": "/projects/kbnook.md"})
	if want := "# KBnoOK\n\nA Go MCP knowledge server for notebooks.\nAppended line.\n"; read["body"] != want {
		t.Errorf("body after edits = %q, want %q", read["body"], want)
	}

	hits := call(t, cs, "note_search", args{"query": "knowledge"})["hits"].([]any)
	if len(hits) != 1 || hits[0].(map[string]any)["id"] != "projects/kbnook" {
		t.Errorf("note_search hits = %v, want projects/kbnook", hits)
	}
	if hit := hits[0].(map[string]any); fmt.Sprint(hit["matched_terms"]) != "[knowledge]" || hit["score"].(float64) <= 0 || hit["score"].(float64) > 1 {
		t.Errorf("hit = %v; want matched_terms [knowledge] and a score between 0 and 1", hit)
	}

	again := call(t, cs, "note_write", args{"id": "notes/kbnook", "title": "KBnoOK", "body": "The same thing, written twice.\n"})
	if similar, _ := again["similar"].([]any); len(similar) != 1 || similar[0].(map[string]any)["id"] != "projects/kbnook" {
		t.Errorf("similar = %v; want projects/kbnook, which has the same title", again["similar"])
	}
	if replaced := call(t, cs, "note_write", args{"id": "notes/kbnook", "body": "Changed.\n"}); replaced["similar"] != nil {
		t.Errorf("similar on a replaced note = %v; want it only on creation", replaced["similar"])
	}
	call(t, cs, "note_delete", args{"id": "notes/kbnook"})
	if notes := call(t, cs, "note_list", args{"prefix": "projects/"})["notes"].([]any); len(notes) != 1 {
		t.Errorf("note_list = %v, want one note", notes)
	}
	if idx := call(t, cs, "note_read", args{"id": "index"}); !strings.Contains(idx["body"].(string), "[KBnoOK](projects/kbnook.md) - What kbnook is.") {
		t.Errorf("index = %q, want an entry for the note", idx["body"])
	}

	call(t, cs, "note_delete", args{"id": "projects/kbnook", "summary": "done"})
	// The deletion keeps the content as a revision, so reading the deleted
	// note says how to get it back instead of only that it is gone.
	msg := callErr(t, cs, "note_read", args{"id": "projects/kbnook"})
	if !strings.Contains(msg, "deleted") || !strings.Contains(msg, "version") {
		t.Errorf("reading a deleted note: %q; want a message naming the kept revision", msg)
	}
	if log := call(t, cs, "note_read", args{"id": "log"})["body"].(string); !strings.Contains(log, "**Deletion**: [KBnoOK](/projects/kbnook.md) - done (test-agent/1.2)") {
		t.Errorf("log does not record the deletion:\n%s", log)
	}
}

func TestEachAgentGetsItsOwnNotebook(t *testing.T) {
	svc := newService(t)
	a := connect(t, svc, "agent-a")
	b := connect(t, svc, "agent-b")

	call(t, a, "note_write", args{"id": "prefs", "body": "likes tabs"})
	call(t, b, "note_write", args{"id": "prefs", "body": "likes spaces"})

	if got := call(t, a, "note_read", args{"id": "prefs"})["body"]; got != "likes tabs\n" {
		t.Errorf("agent-a reads %q from its own notebook, want its own note", got)
	}
	if hits := call(t, b, "note_search", args{"query": "tabs"})["hits"].([]any); len(hits) != 0 {
		t.Errorf("agent-b's default search found agent-a's note: %v", hits)
	}

	t.Run("one search covers several notebooks", func(t *testing.T) {
		hits := call(t, b, "note_search", args{"query": "likes", "notebooks": []string{"agent-a", "agent-b"}})["hits"].([]any)
		var got []string
		for _, h := range hits {
			got = append(got, fmt.Sprint(h.(map[string]any)["notebook"], ":", h.(map[string]any)["id"]))
		}
		if !slices.Equal(got, []string{"agent-a:prefs", "agent-b:prefs"}) {
			t.Errorf("hits = %v; want prefs from both notebooks, each naming its own", got)
		}
		if msg := callErr(t, b, "note_search", args{"query": "likes", "notebook": "agent-a", "notebooks": []string{"agent-b"}}); !strings.Contains(msg, "one of them") {
			t.Errorf("notebook together with notebooks: %q; want to be told to pass one", msg)
		}
	})
	t.Run("another notebook is reachable only by naming it", func(t *testing.T) {
		if got := call(t, b, "note_read", args{"notebook": "agent-a", "id": "prefs"})["body"]; got != "likes tabs\n" {
			t.Errorf("explicit read of agent-a = %q", got)
		}
	})
	t.Run("notebook_list shows both and names the caller's own", func(t *testing.T) {
		out := call(t, b, "notebook_list", nil)
		if len(out["notebooks"].([]any)) != 2 || out["default_notebook"] != "agent-b" {
			t.Errorf("notebook_list = %v", out)
		}
	})
	t.Run("shared notebooks are created explicitly", func(t *testing.T) {
		msg := callErr(t, a, "note_write", args{"notebook": "team", "id": "x", "body": "y"})
		if !strings.Contains(msg, `notebook "team"`) || !strings.Contains(msg, "notebook_create") {
			t.Errorf("writing to a missing notebook: %q; want it named and notebook_create suggested", msg)
		}
		call(t, a, "notebook_create", args{"id": "team", "title": "Team"})
		call(t, a, "note_write", args{"notebook": "team", "id": "x", "body": "y"})
		if got := call(t, b, "note_read", args{"notebook": "team", "id": "x"})["body"]; got != "y\n" {
			t.Errorf("agent-b reads %q from the shared notebook", got)
		}
		if msg := callErr(t, b, "notebook_create", args{"id": "team"}); !strings.Contains(msg, "already exists") {
			t.Errorf("creating an existing notebook: %q", msg)
		}
	})
}

func TestToolErrorsTellTheModelWhatToDo(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	call(t, cs, "note_write", args{"id": "n", "body": "one two one"})

	tests := []struct {
		name string
		tool string
		args args
		want []string // substrings of the message
	}{
		{"bad note ID", "note_write", args{"id": "Bad ID", "body": "x"}, []string{"invalid id", "lowercase"}},
		{"bad notebook ID", "note_read", args{"notebook": "../x", "id": "n"}, []string{"invalid notebook"}},
		{"reserved ID", "note_write", args{"id": "index", "body": "x"}, []string{"read-only"}},
		{"create without body", "note_write", args{"id": "new"}, []string{"invalid body", "required"}},
		{"bad status", "note_write", args{"id": "n", "status": "done"}, []string{"draft, stable, deprecated"}},
		{"bad stale_after", "note_write", args{"id": "n", "stale_after": "soon"}, []string{"invalid stale_after", "30d"}},
		{"stale version", "note_write", args{"id": "n", "body": "x", "if_version": "0000"}, []string{"changed since", "note_read"}},
		{"create_only on existing", "note_write", args{"id": "n", "body": "x", "create_only": true}, []string{"already exists"}},
		{"ambiguous edit", "note_edit", args{"id": "n", "old_text": "one", "new_text": "x"}, []string{"occurs 2 times", "replace_all"}},
		{"edit text absent", "note_edit", args{"id": "n", "old_text": "zzz", "new_text": "x"}, []string{"does not occur", "copy the text exactly"}},
		{"missing note", "note_delete", args{"id": "nope"}, []string{"not found", "note_list"}},
		{"empty query", "note_search", args{"query": " "}, []string{"invalid query"}},
		{"bad cursor", "note_list", args{"cursor": "abc"}, []string{"invalid cursor"}},
		{"offset out of range", "note_read", args{"id": "n", "offset": 9999}, []string{"invalid offset"}},
		{"unknown ADR", "adr_update", args{"adr": "9", "status": "accepted"}, []string{"ADR 9", "not found"}},
		{"superseded set by hand", "adr_update", args{"adr": "1", "status": "superseded"}, []string{"adr_create", "supersedes"}},
		{"ADR without decision", "adr_create", args{"title": "T", "decision": " "}, []string{"invalid decision"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := callErr(t, cs, tt.tool, tt.args)
			for _, want := range tt.want {
				if !strings.Contains(msg, want) {
					t.Errorf("message %q does not contain %q", msg, want)
				}
			}
		})
	}
}

func TestNoteReadTruncatesLongBodies(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	body := strings.Repeat("é", 1000) + "\n" // 2001 bytes; every other byte splits a rune
	call(t, cs, "note_write", args{"id": "long", "body": body})

	var got strings.Builder
	offset := 0
	for range 10 {
		out := call(t, cs, "note_read", args{"id": "long", "offset": offset, "max_bytes": 701})
		part := out["body"].(string)
		if out["truncated"] != true {
			got.WriteString(part)
			break
		}
		marker := strings.Index(part, "\n[truncated:")
		if marker < 0 {
			t.Fatalf("truncated part has no marker: %q", part[len(part)-40:])
		}
		got.WriteString(part[:marker])
		offset = int(out["next_offset"].(float64))
	}
	if got.String() != body {
		t.Errorf("reading in parts returned %d bytes, want the %d-byte body intact", got.Len(), len(body))
	}
}

func TestADRsOverMCP(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")

	first := call(t, cs, "adr_create", args{"title": "Use SQLite", "context": "We need storage.", "decision": "Use SQLite.", "status": "accepted"})
	if first["id"] != "adr/0001-use-sqlite" || first["type"] != "ADR" || first["adr_status"] != "accepted" {
		t.Errorf("adr_create = %v", first)
	}
	second := call(t, cs, "adr_create", args{"title": "Use plain files", "decision": "Store markdown files.", "supersedes": []string{"1"}})
	if second["id"] != "adr/0002-use-plain-files" || second["adr_status"] != "proposed" || second["status"] != "draft" {
		t.Errorf("second adr_create = %v", second)
	}
	accepted := call(t, cs, "adr_update", args{"adr": "2", "status": "accepted", "summary": "agreed in review"})
	if accepted["adr_status"] != "accepted" || accepted["status"] != "stable" {
		t.Errorf("adr_update = %v", accepted)
	}

	old := call(t, cs, "note_read", args{"id": "adr/0001-use-sqlite"})
	extra, _ := old["extra"].(map[string]any)
	if old["adr_status"] != "superseded" || old["status"] != "deprecated" || extra["superseded_by"] != "/adr/0002-use-plain-files.md" {
		t.Errorf("superseded ADR = status %v/%v, extra %v", old["adr_status"], old["status"], extra)
	}
	if adrs := call(t, cs, "note_list", args{"type": "ADR"})["notes"].([]any); len(adrs) != 2 {
		t.Errorf("note_list type ADR = %d notes, want 2", len(adrs))
	}
}

func TestLinksAndBacklinksOverMCP(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	call(t, cs, "note_write", args{"id": "services/billing", "title": "Billing", "body": "Owned by [Ada](/people/ada.md). See [ledger](ledger.md)."})
	call(t, cs, "note_write", args{"id": "people/ada", "title": "Ada", "body": "On call for [billing](/services/billing.md)."})
	call(t, cs, "note_write", args{"id": "runbooks/refund", "body": "Touches [billing](/services/billing.md)."})

	read := call(t, cs, "note_read", args{"id": "services/billing"})
	links, backlinks := read["links"].([]any), read["backlinks"].([]any)
	if len(links) != 2 || read["links_total"] != float64(2) {
		t.Fatalf("links = %v (total %v), want 2", links, read["links_total"])
	}
	if ada := links[0].(map[string]any); ada["id"] != "people/ada" || ada["title"] != "Ada" || ada["missing"] != nil {
		t.Errorf("first link = %v, want people/ada with its title", ada)
	}
	if ledger := links[1].(map[string]any); ledger["id"] != "services/ledger" || ledger["missing"] != true {
		t.Errorf("second link = %v, want services/ledger flagged missing", ledger)
	}
	if len(backlinks) != 2 || backlinks[0].(map[string]any)["id"] != "people/ada" || backlinks[1].(map[string]any)["id"] != "runbooks/refund" {
		t.Errorf("backlinks = %v, want people/ada and runbooks/refund", backlinks)
	}

	listed := call(t, cs, "note_list", args{"linked_to": "/services/billing.md", "prefix": "runbooks/"})["notes"].([]any)
	if len(listed) != 1 || listed[0].(map[string]any)["id"] != "runbooks/refund" {
		t.Errorf("note_list linked_to with a prefix = %v, want only runbooks/refund", listed)
	}
	if msg := callErr(t, cs, "note_list", args{"linked_to": "Not An ID"}); !strings.Contains(msg, "invalid linked_to") {
		t.Errorf("bad linked_to: %q", msg)
	}
	if idx := call(t, cs, "note_read", args{"id": "index"}); len(idx["links"].([]any)) != 0 || len(idx["backlinks"].([]any)) != 0 {
		t.Errorf("the index reports links: %v", idx)
	}
}
