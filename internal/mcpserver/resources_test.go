package mcpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/mcpserver"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// TestCapturePolicyIsQuoted holds ADR 9 item 1: the instructions and the
// tools a rule concerns carry the same sentences, word for word.
func TestCapturePolicyIsQuoted(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	instructions := cs.InitializeResult().Instructions
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	desc := map[string]string{}
	for _, tool := range res.Tools {
		desc[tool.Name] = tool.Description
	}
	rules := map[string]string{
		"search": "an empty result means nothing was recorded, not that the thing is false",
		"store":  "do not store what the code or its docs already say, summaries of the conversation, guesses, or secrets",
		"fix":    "fix it in place with note_edit or note_write instead of writing a second note",
	}
	quoters := map[string][]string{
		"search": {"note_search"},
		"store":  {"note_write"},
		"fix":    {"note_write", "note_edit"},
	}
	for rule, text := range rules {
		if !strings.Contains(instructions, text) {
			t.Errorf("instructions lack the %s rule %q", rule, text)
		}
		for _, tool := range quoters[rule] {
			if !strings.Contains(desc[tool], text) {
				t.Errorf("%s does not quote the %s rule %q", tool, rule, text)
			}
		}
	}
}

func readResource(t *testing.T, cs *mcp.ClientSession, uri string) (string, error) {
	t.Helper()
	res, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		return "", err
	}
	if len(res.Contents) != 1 || res.Contents[0].URI != uri || res.Contents[0].MIMEType != "text/markdown" {
		t.Fatalf("read %s: contents %+v, want one text/markdown item for the URI", uri, res.Contents)
	}
	return res.Contents[0].Text, nil
}

// links calls a tool and returns the URIs of the resource links in its
// content, checking that the first content item is the structured result
// as JSON, as the SDK writes it for a result without links.
func links(t *testing.T, cs *mcp.ClientSession, tool string, a args) []string {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: a})
	if err != nil || res.IsError {
		t.Fatalf("%s: %v %s", tool, err, text(res))
	}
	first, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: first content is %T, want the result as JSON text", tool, res.Content[0])
	}
	var fromText, structured any
	if err := json.Unmarshal([]byte(first.Text), &fromText); err != nil {
		t.Fatalf("%s: text content is not JSON: %v", tool, err)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	json.Unmarshal(raw, &structured)
	if !reflect.DeepEqual(fromText, structured) {
		t.Errorf("%s: text content %s differs from structured content %s", tool, first.Text, raw)
	}
	var uris []string
	for _, c := range res.Content[1:] {
		l, ok := c.(*mcp.ResourceLink)
		if !ok {
			t.Fatalf("%s: content item %T, want resource links after the JSON", tool, c)
		}
		uris = append(uris, l.URI)
	}
	return uris
}

func TestNotesAreResources(t *testing.T) {
	svc := newService(t)
	cs := connect(t, svc, "agent-a")
	ctx := t.Context()

	tmpl, err := cs.ListResourceTemplates(ctx, nil)
	if err != nil || len(tmpl.ResourceTemplates) != 1 || tmpl.ResourceTemplates[0].URITemplate != "kbnook://{notebook}/{+id}" {
		t.Fatalf("resource templates = %+v, %v; want the note template", tmpl, err)
	}

	body := "# Deploy\nRoll back with the revert job.\n"
	if got := links(t, cs, "note_write", args{"id": "runbooks/deploy", "body": body}); !reflect.DeepEqual(got, []string{"kbnook://agent-a/runbooks/deploy"}) {
		t.Errorf("note_write links = %v", got)
	}
	if got := links(t, cs, "note_edit", args{"id": "runbooks/deploy", "new_text": "Then tell the channel.\n"}); !reflect.DeepEqual(got, []string{"kbnook://agent-a/runbooks/deploy"}) {
		t.Errorf("note_edit links = %v", got)
	}
	call(t, cs, "note_write", args{"id": "runbooks/rollback", "body": "Rollback means the revert job.\n"})
	if got := links(t, cs, "note_search", args{"query": "revert"}); len(got) != 2 || !strings.HasPrefix(got[0], "kbnook://agent-a/runbooks/") {
		t.Errorf("note_search links = %v, want one per hit", got)
	}
	if got := links(t, cs, "adr_create", args{"title": "Use the revert job", "decision": "Roll back with the revert job."}); !reflect.DeepEqual(got, []string{"kbnook://agent-a/adr/0001-use-the-revert-job"}) {
		t.Errorf("adr_create links = %v", got)
	}

	// A link resolves to the body note_read returns.
	got, err := readResource(t, cs, "kbnook://agent-a/runbooks/deploy")
	if err != nil {
		t.Fatal(err)
	}
	if read := call(t, cs, "note_read", args{"id": "runbooks/deploy"}); got != read["body"] {
		t.Errorf("resource text %q, note_read body %q", got, read["body"])
	}
	if got, err := readResource(t, cs, "kbnook://agent-a/index"); err != nil || !strings.Contains(got, "runbooks/deploy") {
		t.Errorf("index resource = %q, %v", got, err)
	}

	// Other notebooks are reachable by name; nothing missing is invented.
	call(t, cs, "notebook_create", args{"id": "team"})
	call(t, cs, "note_write", args{"notebook": "team", "id": "oncall", "body": "Pager rota.\n"})
	if got, err := readResource(t, cs, "kbnook://team/oncall"); err != nil || got != "Pager rota.\n" {
		t.Errorf("team resource = %q, %v", got, err)
	}
	// A URI the template does not match is refused by the SDK before the handler.
	if _, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "kbnook://agent-a/Not Valid"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("read of a URI outside the template: err = %v, want resource not found", err)
	}
	for _, tc := range []struct{ uri, want string }{
		{"kbnook://agent-a/runbooks/missing", "call note_list or note_search"},
		{"kbnook://nobody/oncall", "call notebook_list"},
		{"kbnook://agent-a/Runbooks/Deploy", "invalid id"},
		{"kbnook://Bad/oncall", "invalid"},
	} {
		_, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: tc.uri})
		var je *jsonrpc.Error
		if !errors.As(err, &je) || je.Code != mcp.CodeResourceNotFound || !strings.Contains(je.Message, "Resource not found: ") || !strings.Contains(je.Message, tc.want) || !strings.Contains(string(je.Data), tc.uri[:9]) {
			t.Errorf("read %s: err = %v, want resource-not-found saying %q, with the URI as data", tc.uri, err, tc.want)
		}
	}
}

// flakyStore fails every read once broken is set, and every List once
// listBroken is set.
type flakyStore struct {
	notebook.Store
	broken     atomic.Bool
	listBroken atomic.Bool
}

func (f *flakyStore) Get(ctx context.Context, key string) ([]byte, string, error) {
	if f.broken.Load() {
		return nil, "", errors.New("disk on fire")
	}
	return f.Store.Get(ctx, key)
}

func (f *flakyStore) List(ctx context.Context, prefix string) ([]notebook.Object, error) {
	if f.broken.Load() || f.listBroken.Load() {
		return nil, errors.New("disk on fire")
	}
	return f.Store.List(ctx, prefix)
}

// A store failure is not "not found": the model is told to retry, and the
// cause stays in the server's log.
func TestResourceStoreFailureIsNotNotFound(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &flakyStore{Store: fs}
	cs := connect(t, notebook.NewService(st), "agent-a")
	call(t, cs, "note_write", args{"id": "a", "body": "text\n"})

	st.broken.Store(true)
	_, err = cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "kbnook://agent-a/a"})
	if err == nil || strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), "retry") {
		t.Errorf("err = %v, want a retry message that is not resource-not-found", err)
	}
	if err != nil && strings.Contains(err.Error(), "disk on fire") {
		t.Errorf("err = %v leaks the store's error", err)
	}
}

// Each failure class reaches the model as a message that says what to try.
func TestToolErrorsSayWhatToTry(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &flakyStore{Store: fs}
	cs := connect(t, notebook.NewService(st), "agent-a")
	call(t, cs, "note_write", args{"id": "a", "body": "one\n"})
	call(t, cs, "notebook_create", args{"id": "team"})

	for _, tc := range []struct {
		name string
		tool string
		a    args
		want string
	}{
		{"missing note", "note_read", args{"id": "nope"}, "note_list or note_search"},
		{"missing notebook", "note_read", args{"notebook": "ghost", "id": "a"}, "notebook_list"},
		{"existing notebook", "notebook_create", args{"id": "team"}, "pick another ID"},
		{"existing note", "note_write", args{"id": "a", "body": "two\n", "create_only": true}, "note_read"},
		{"stale version", "note_write", args{"id": "a", "body": "two\n", "if_version": "0000"}, "note_read"},
		{"delete bad id", "note_delete", args{"id": "Bad ID"}, "invalid id"},
		{"delete bad notebook", "note_delete", args{"notebook": "Bad Name", "id": "a"}, "invalid"},
		{"delete missing", "note_delete", args{"id": "nope"}, "note_list or note_search"},
	} {
		if got := callErr(t, cs, tc.tool, tc.a); !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q lacks %q", tc.name, got, tc.want)
		}
	}

	st.broken.Store(true)
	if got := callErr(t, cs, "note_read", args{"id": "a"}); !strings.Contains(got, "retry once") || strings.Contains(got, "disk on fire") {
		t.Errorf("store failure: %q, want a generic retry message", got)
	}
}

// The notebook log names the client by its own name and version, and
// falls back when the client gives none.
func TestActorNamesTheClient(t *testing.T) {
	for _, tc := range []struct{ name, version, want string }{
		{"test agent", "1.2", "test-agent/1.2"},
		{"solo", "", "solo"},
		{"", "", "kbnook"}, // a client that names itself nothing
	} {
		s := mcpserver.New(newService(t), mcpserver.Config{Version: "test", DefaultNotebook: "agent-a"})
		st, ct := mcp.NewInMemoryTransports()
		ss, err := s.Connect(t.Context(), st, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer ss.Close()
		cs, err := mcp.NewClient(&mcp.Implementation{Name: tc.name, Version: tc.version}, nil).Connect(t.Context(), ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		out := call(t, cs, "note_write", args{"id": "a", "body": "x\n"})
		if out["updated_by"] != tc.want {
			t.Errorf("client %q/%q: updated_by = %v, want %q", tc.name, tc.version, out["updated_by"], tc.want)
		}
	}
}

// A resource is bounded like note_read's default, cut on a rune boundary,
// and says how to read on; a short note is returned whole.
func TestResourceBodyIsBounded(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	long := strings.Repeat("é", 20_000) // 40000 bytes
	call(t, cs, "note_write", args{"id": "long", "body": long})
	got, err := readResource(t, cs, "kbnook://agent-a/long")
	if err != nil {
		t.Fatal(err)
	}
	body, marker, found := strings.Cut(got, "\n[truncated: ")
	if !found || len(body) > 32_000 || !utf8.ValidString(body) || !strings.HasPrefix(long, body) {
		t.Fatalf("got %d bytes, valid UTF-8 %v, marker %v; want a prefix of at most 32000 bytes and a marker", len(got), utf8.ValidString(body), found)
	}
	total := int(call(t, cs, "note_read", args{"id": "long", "max_bytes": 1})["total_bytes"].(float64))
	if want := fmt.Sprintf("%d of %d bytes shown; call note_read with this id and offset=%d", len(body), total, len(body)); !strings.Contains(marker, want) {
		t.Errorf("marker %q lacks %q", marker, want)
	}
	// note_read continues exactly where the marker says.
	rest := call(t, cs, "note_read", args{"id": "long", "offset": len(body)})
	if !strings.HasPrefix(rest["body"].(string), long[len(body):len(body)+10]) {
		t.Errorf("note_read at offset %d does not continue the resource", len(body))
	}
}

// A read does not write: it does not create the session's own notebook.
func TestResourceReadCreatesNothing(t *testing.T) {
	svc := newService(t)
	cs := connect(t, svc, "agent-a")
	if _, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "kbnook://agent-a/x"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v, want resource not found", err)
	}
	nbs, _, err := svc.Notebooks(t.Context(), notebook.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if len(nbs) != 0 {
		t.Errorf("notebooks after a resource read = %v, want none", nbs)
	}
}
