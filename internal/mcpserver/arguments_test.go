package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// Every tool refuses a malformed notebook name or note ID in words that name
// the argument and say what is valid, and does nothing.
func TestToolsRefuseMalformedArguments(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	call(t, cs, "note_write", args{"id": "a", "body": "x\n"})
	for _, tc := range []struct {
		name string
		tool string
		a    args
		want string
	}{
		{"write: notebook", "note_write", args{"notebook": "Bad Name", "id": "a", "body": "x"}, "invalid"},
		{"write: id", "note_write", args{"id": "Bad ID", "body": "x"}, "invalid id"},
		{"write: status", "note_write", args{"id": "b", "body": "x", "status": "done"}, "invalid status"},
		{"write: stale_after", "note_write", args{"id": "b", "body": "x", "stale_after": "soon"}, "invalid stale_after"},
		{"read: notebook", "note_read", args{"notebook": "Bad Name", "id": "a"}, "invalid"},
		{"read: id", "note_read", args{"id": "Bad ID"}, "invalid id"},
		{"read: offset", "note_read", args{"id": "a", "offset": 9999}, "invalid offset"},
		{"edit: notebook", "note_edit", args{"notebook": "Bad Name", "id": "a", "new_text": "y"}, "invalid"},
		{"edit: id", "note_edit", args{"id": "Bad ID", "new_text": "y"}, "invalid id"},
		{"list: notebook", "note_list", args{"notebook": "Bad Name"}, "invalid"},
		{"search: notebook", "note_search", args{"query": "x", "notebooks": []string{"agent-a", "Bad Name"}}, "invalid"},
		{"delete: notebook", "note_delete", args{"notebook": "Bad Name", "id": "a"}, "invalid"},
		{"notebook_create: id", "notebook_create", args{"id": "Bad Name"}, "invalid"},
		{"adr_create: notebook", "adr_create", args{"notebook": "Bad Name", "title": "T", "decision": "D."}, "invalid"},
		{"adr_create: status", "adr_create", args{"title": "T", "decision": "D.", "status": "bogus"}, "invalid status"},
		{"adr_update: notebook", "adr_update", args{"notebook": "Bad Name", "adr": "1", "status": "accepted"}, "invalid"},
		{"adr_update: status", "adr_update", args{"adr": "1", "status": "bogus"}, "invalid status"},
	} {
		if got := callErr(t, cs, tc.tool, tc.a); !strings.Contains(got, tc.want) {
			t.Errorf("%s: error %q lacks %q", tc.name, got, tc.want)
		}
	}
	// None of the refused calls wrote anything.
	if got := call(t, cs, "note_list", args{}); len(got["notes"].([]any)) != 1 {
		t.Errorf("notes after refused calls = %v, want only a", got["notes"])
	}
}

// A note written with a status keeps it.
func TestNoteWriteKeepsStatus(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	if got := call(t, cs, "note_write", args{"id": "a", "body": "x\n", "status": "draft"}); got["status"] != "draft" {
		t.Errorf("status = %v, want draft", got["status"])
	}
}

// When the store fails, a tool reports it generically and, where the work
// was already done, still succeeds.
func TestToolsWhenTheStoreFails(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &flakyStore{Store: fs}
	cs := connect(t, notebook.NewService(st), "agent-a")
	call(t, cs, "note_write", args{"id": "a", "body": "one\n"})

	st.listBroken.Store(true)
	if got := callErr(t, cs, "notebook_list", args{}); !strings.Contains(got, "retry once") {
		t.Errorf("notebook_list with List failing: %q", got)
	}
	if got := callErr(t, cs, "note_read", args{"id": "a"}); !strings.Contains(got, "retry once") {
		t.Errorf("note_read with List failing (the links come from a listing): %q", got)
	}
	st.listBroken.Store(false)

	st.broken.Store(true)
	if got := callErr(t, cs, "notebook_list", args{}); !strings.Contains(got, "retry once") {
		t.Errorf("notebook_list with the store down: %q", got)
	}
}

// The caller's own notebook cannot be made when the store is down; and a
// note that was saved still reports success when only the look for similar
// notes fails.
func TestFirstUseAndSimilarFailures(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	down := &flakyStore{Store: fs}
	down.broken.Store(true)
	cs := connect(t, notebook.NewService(down), "agent-a")
	if got := callErr(t, cs, "notebook_list", args{}); !strings.Contains(got, "retry once") {
		t.Errorf("notebook_list on first use with the store down: %q", got)
	}

	fs2, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &flakyStore{Store: fs2}
	cs2 := connect(t, notebook.NewService(st), "agent-a")
	call(t, cs2, "note_write", args{"id": "a", "body": "one\n"})
	st.listBroken.Store(true)
	got := call(t, cs2, "note_write", args{"id": "b", "body": "two\n"})
	if got["created"] != true || got["similar"] != nil {
		t.Errorf("write with the similar-notes lookup failing = %v, want created and no hint", got)
	}
}
