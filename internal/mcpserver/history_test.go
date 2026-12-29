package mcpserver_test

import (
	"slices"
	"strings"
	"testing"
)

// TestRevisionHistoryOverMCP holds ADR 9 item 2 on the protocol surface: a
// changed note lists the versions it replaced, one of them reads back, and a
// deleted note is still readable and restorable by version.
func TestRevisionHistoryOverMCP(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")

	call(t, cs, "note_write", args{"id": "runbook", "title": "Deploy", "body": "Roll back with kubectl.\n"})
	first := call(t, cs, "note_read", args{"id": "runbook"})
	if revs := first["revisions"].([]any); len(revs) != 0 {
		t.Errorf("revisions on a note that never changed = %v, want none", revs)
	}
	call(t, cs, "note_write", args{"id": "runbook", "body": "Roll back with the pipeline.\n"})

	second := call(t, cs, "note_read", args{"id": "runbook"})
	revs := second["revisions"].([]any)
	if len(revs) != 1 {
		t.Fatalf("revisions after one replacement = %d, want 1", len(revs))
	}
	rev := revs[0].(map[string]any)
	if rev["version"] == "" || rev["version"] == second["version"] {
		t.Errorf("revision version = %v; want the replaced content's, not the current %v", rev["version"], second["version"])
	}
	if rev["replaced_at"] == "" {
		t.Error("the revision has no replaced_at; a model cannot tell when it was replaced")
	}
	if second["revisions_total"].(float64) != 1 {
		t.Errorf("revisions_total = %v, want 1", second["revisions_total"])
	}

	// Reading the revision returns what the note said before the change.
	old := call(t, cs, "note_read", args{"id": "runbook", "version": rev["version"]})
	if old["body"] != "Roll back with kubectl.\n" {
		t.Errorf("revision body = %q, want the replaced body", old["body"])
	}
	if old["historical"] != true {
		t.Errorf("historical = %v, want true when reading an earlier version", old["historical"])
	}
	// The current content is still what it was: reading a revision never
	// changes the note.
	if now := call(t, cs, "note_read", args{"id": "runbook"}); now["body"] != "Roll back with the pipeline.\n" || now["historical"] != nil {
		t.Errorf("the note after reading a revision = %q historical %v", now["body"], now["historical"])
	}
}

// TestDeletedNoteIsRestorableOverMCP is the reason item 2 exists: an agent
// that deleted the wrong note can get it back without the store's help.
func TestDeletedNoteIsRestorableOverMCP(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")

	call(t, cs, "note_write", args{"id": "keep", "title": "Keep me", "body": "What mattered.\n"})
	version := call(t, cs, "note_read", args{"id": "keep"})["version"].(string)
	call(t, cs, "note_delete", args{"id": "keep"})

	// Reading the deleted note is still an error, but one that says how to
	// get the content back instead of only that it is gone.
	msg := callErr(t, cs, "note_read", args{"id": "keep"})
	if !strings.Contains(msg, "deleted") || !strings.Contains(msg, version) {
		t.Errorf("reading a deleted note: %q; want it to name the kept version %q", msg, version)
	}

	restored := call(t, cs, "note_read", args{"id": "keep", "version": version})
	if restored["body"] != "What mattered.\n" || restored["title"] != "Keep me" {
		t.Errorf("deleted note by version = (title %v, body %v)", restored["title"], restored["body"])
	}
	if restored["historical"] != true {
		t.Error("reading a deleted note by version should say it is not the live content")
	}

	// Writing that content back restores the note.
	call(t, cs, "note_write", args{"id": "keep", "title": restored["title"], "body": restored["body"]})
	back := call(t, cs, "note_list", args{"prefix": ""})
	ids := make([]string, 0)
	for _, n := range back["notes"].([]any) {
		ids = append(ids, n.(map[string]any)["id"].(string))
	}
	if !slices.Contains(ids, "keep") {
		t.Errorf("note_list = %v; the restored note is not back", ids)
	}
}

// TestUnknownRevisionIsAToolError holds that a version nobody kept names the
// ones that exist, so a model retries with a real one.
func TestUnknownRevisionIsAToolError(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	call(t, cs, "note_write", args{"id": "a", "body": "one\n"})
	call(t, cs, "note_write", args{"id": "a", "body": "two\n"})
	revs := call(t, cs, "note_read", args{"id": "a"})["revisions"].([]any)
	real := revs[0].(map[string]any)["version"].(string)

	msg := callErr(t, cs, "note_read", args{"id": "a", "version": "nope"})
	if !strings.Contains(msg, "nope") {
		t.Errorf("error = %q; want it to name the version asked for", msg)
	}
	if !strings.Contains(msg, real) {
		t.Errorf("error = %q; want it to name the versions that are kept (%s)", msg, real)
	}

	// A note that never changed has nothing to read, and says so.
	call(t, cs, "note_write", args{"id": "fresh", "body": "new\n"})
	if msg := callErr(t, cs, "note_read", args{"id": "fresh", "version": "nope"}); !strings.Contains(msg, "no kept earlier versions") {
		t.Errorf("error on a note that never changed = %q; want it to say there are none", msg)
	}
}

// TestNoteReadSchemaAdvertisesVersion holds the contract a client reads: the
// argument and the output field a model is told about are in the schema.
func TestNoteReadSchemaAdvertisesVersion(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "note_read" {
			continue
		}
		if !strings.Contains(tool.Description, "revision") {
			t.Error("note_read does not mention revisions in its description")
		}
		raw := string(tool.InputSchema.(map[string]any)["properties"].(map[string]any)["version"].(map[string]any)["description"].(string))
		if raw == "" {
			t.Error("the version argument has no description for the model")
		}
		return
	}
	t.Fatal("note_read is not listed")
}
