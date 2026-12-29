package notebook_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// TestHistoryKeepsReplacedContent holds ADR 9 item 2: a write, edit or delete
// keeps the content it replaced, and that content can be read back by its
// version and used to restore the note.
func TestHistoryKeepsReplacedContent(t *testing.T) {
	svc, _ := newService(t)

	first := write(t, svc, "projects/kbnook", "First body.\n")
	second := write(t, svc, "projects/kbnook", "Second body.\n")

	revs, err := svc.Revisions(t.Context(), nb, "projects/kbnook")
	if err != nil {
		t.Fatalf("Revisions: %v", err)
	}
	if len(revs) != 1 {
		t.Fatalf("Revisions after one replacement = %d, want 1", len(revs))
	}
	if revs[0].Version != first.Version {
		t.Errorf("revision version = %q, want the replaced content's %q", revs[0].Version, first.Version)
	}
	if revs[0].Version == second.Version {
		t.Error("the revision is the content just written, not the content it replaced")
	}

	got, err := svc.Revision(t.Context(), nb, "projects/kbnook", first.Version)
	if err != nil {
		t.Fatalf("Revision: %v", err)
	}
	if got.Body != "First body.\n" {
		t.Errorf("revision body = %q, want the replaced %q", got.Body, "First body.\n")
	}
	if got.Title != first.Title || got.Type != first.Type {
		t.Errorf("revision = (title %q, type %q), want the replaced note's (%q, %q)", got.Title, got.Type, first.Title, first.Type)
	}
}

func TestEditAndDeleteKeepHistory(t *testing.T) {
	svc, _ := newService(t)

	orig := write(t, svc, "runbook", "Roll back with kubectl.\n")
	edited, err := svc.EditNote(t.Context(), nb, notebook.EditParams{
		ID: "runbook", Old: "kubectl", New: "the pipeline", Change: notebook.Change{Actor: "test/1"},
	})
	if err != nil {
		t.Fatalf("EditNote: %v", err)
	}
	if err := svc.DeleteNote(t.Context(), nb, "runbook", notebook.Change{Actor: "test/1", Summary: "gone"}); err != nil {
		t.Fatalf("DeleteNote: %v", err)
	}

	revs, err := svc.Revisions(t.Context(), nb, "runbook")
	if err != nil {
		t.Fatalf("Revisions: %v", err)
	}
	if len(revs) != 2 {
		t.Fatalf("Revisions after an edit and a delete = %d, want 2 (the original and the edited body)", len(revs))
	}

	// The edge and the delete each kept what they replaced, and the deleted
	// note's content is still readable by version.
	for _, tc := range []struct {
		name    string
		version string
		want    string
	}{
		{"the edit kept the original", orig.Version, "Roll back with kubectl.\n"},
		{"the delete kept the edited body", edited.Version, "Roll back with the pipeline.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, err := svc.Revision(t.Context(), nb, "runbook", tc.version)
			if err != nil {
				t.Fatalf("Revision(%q): %v", tc.version, err)
			}
			if n.Body != tc.want {
				t.Errorf("body = %q, want %q", n.Body, tc.want)
			}
		})
	}

	// The note itself is gone from the live bundle, so listing it finds
	// nothing while its history stays.
	if _, err := svc.Note(t.Context(), nb, "runbook"); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("Note after delete: %v, want ErrNotFound", err)
	}
	notes, _, err := svc.ListNotes(t.Context(), nb, notebook.ListParams{})
	if err != nil {
		t.Fatalf("ListNotes: %v", err)
	}
	for _, n := range notes {
		if n.ID == "runbook" {
			t.Error("the deleted note still appears in the listing")
		}
	}
}

// TestHistoryRestoresADeletedNote is the point of the item: a note an agent
// deleted by mistake is written back from its revision, unchanged.
func TestHistoryRestoresADeletedNote(t *testing.T) {
	svc, _ := newService(t)

	orig := write(t, svc, "decision", "Use plain files.\n")
	if err := svc.DeleteNote(t.Context(), nb, "decision", notebook.Change{Actor: "test/1"}); err != nil {
		t.Fatalf("DeleteNote: %v", err)
	}
	rev, err := svc.Revision(t.Context(), nb, "decision", orig.Version)
	if err != nil {
		t.Fatalf("Revision: %v", err)
	}
	body := rev.Body
	restored, created, err := svc.WriteNote(t.Context(), nb, notebook.WriteParams{
		ID: "decision", Body: &body, Title: &rev.Title, Change: notebook.Change{Actor: "test/1", Summary: "restored"},
	})
	if err != nil {
		t.Fatalf("WriteNote to restore: %v", err)
	}
	if !created {
		t.Error("the restored note already existed; the delete did not take")
	}
	if restored.Body != orig.Body || restored.Title != orig.Title {
		t.Errorf("restored note = (title %q, body %q), want (%q, %q)", restored.Title, restored.Body, orig.Title, orig.Body)
	}
}

// TestHistoryIsBoundedToTheNewestTwenty holds the trim: a note changed far
// more often than the limit keeps twenty revisions, each one of the newest.
func TestHistoryIsBoundedToTheNewestTwenty(t *testing.T) {
	// An advancing clock, so each change has its own timestamp as it does in
	// a real deployment.
	dir := t.TempDir()
	st, err := store.OpenFS(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	var tick int
	svc := notebook.NewService(st, notebook.WithClock(func() time.Time { tick++; return testNow.Add(time.Duration(tick) * time.Second) }))
	if _, err := svc.CreateNotebook(t.Context(), nb, "Agent A", ""); err != nil {
		t.Fatalf("create notebook: %v", err)
	}

	const edits = notebook.MaxRevisions + 5
	for i := range edits {
		write(t, svc, "churn", fmt.Sprintf("Body %d.\n", i))
	}

	revs, err := svc.Revisions(t.Context(), nb, "churn")
	if err != nil {
		t.Fatalf("Revisions: %v", err)
	}
	if len(revs) != notebook.MaxRevisions {
		t.Fatalf("Revisions after %d writes = %d, want the limit of %d", edits, len(revs), notebook.MaxRevisions)
	}
	// The oldest five contents were dropped, so the oldest kept revision
	// holds the sixth body written and the newest the last replaced one.
	oldestKept := edits - 1 - notebook.MaxRevisions
	for i := range 5 {
		oldest := revs[len(revs)-1-i]
		n, err := svc.Revision(t.Context(), nb, "churn", oldest.Version)
		if err != nil {
			t.Fatalf("Revision of a kept version: %v", err)
		}
		want := fmt.Sprintf("Body %d.\n", oldestKept+i)
		if n.Body != want {
			t.Errorf("oldest remaining revision %d holds %q, want %q", i, n.Body, want)
		}
	}
}

// TestHistoryRevisionsAreNewestFirst holds the order the tool promises.
func TestHistoryRevisionsAreNewestFirst(t *testing.T) {
	svc, _ := newService(t)
	for i := range 3 {
		write(t, svc, "ordered", fmt.Sprintf("Body %d.\n", i))
	}
	revs, err := svc.Revisions(t.Context(), nb, "ordered")
	if err != nil {
		t.Fatalf("Revisions: %v", err)
	}
	if len(revs) != 2 {
		t.Fatalf("Revisions = %d, want 2", len(revs))
	}
	for i := 1; i < len(revs); i++ {
		if revs[i].At.After(revs[i-1].At) {
			t.Errorf("revision %d is newer than the one before it: %v after %v", i, revs[i].At, revs[i-1].At)
		}
	}
}

// TestRevisionUnknownVersionIsNotFound holds that asking for a version that
// was never kept is a not-found, not a silent read of the wrong content.
func TestRevisionUnknownVersionIsNotFound(t *testing.T) {
	svc, _ := newService(t)
	write(t, svc, "once", "Only body.\n")

	for _, tc := range []struct{ name, version string }{
		{"a version that never existed", "deadbeefdeadbeef"},
		{"a note that was never written", "v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := notebook.NoteID("once")
			if tc.name != "a version that never existed" {
				id = "never"
			}
			if _, err := svc.Revision(t.Context(), nb, id, tc.version); !errors.Is(err, notebook.ErrNotFound) {
				t.Errorf("Revision = %v, want ErrNotFound", err)
			}
		})
	}
}

// TestHistoryKeepsTheNoteItWasWrittenAs holds that a revision is the note as
// it was, frontmatter and all: restoring it restores tags and description
// too, not only the body.
func TestHistoryKeepsTheNoteItWasWrittenAs(t *testing.T) {
	svc, _ := newService(t)

	write(t, svc, "tagged", "First.\n", func(p *notebook.WriteParams) {
		p.Tags = []string{"ops", "edge"}
		p.Description = ptr("what it was")
	})
	write(t, svc, "tagged", "Second.\n")

	revs, err := svc.Revisions(t.Context(), nb, "tagged")
	if err != nil || len(revs) != 1 {
		t.Fatalf("Revisions = %v, %v; want one", revs, err)
	}
	old, err := svc.Revision(t.Context(), nb, "tagged", revs[0].Version)
	if err != nil {
		t.Fatalf("Revision: %v", err)
	}
	if got := strings.Join(old.Tags, ","); got != "edge,ops" {
		t.Errorf("revision tags = %q, want edge,ops", got)
	}
	if old.Description != "what it was" {
		t.Errorf("revision description = %q, want %q", old.Description, "what it was")
	}
}

// TestHistoryLivesOutsideTheBundle holds that revisions are stored beside the
// bundle, so a notebook stays a plain OKF bundle a person can read.
func TestHistoryLivesOutsideTheBundle(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "one\n")
	write(t, svc, "a", "two\n")

	// The bundle must hold the note and its index and log, nothing from the
	// history: a walk of bundles/agent-a finds no revision of "a".
	st, err := store.OpenFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	objs, err := st.List(t.Context(), "bundles/agent-a/")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range objs {
		if strings.Contains(o.Key, "history") {
			t.Errorf("bundle holds a revision: %q", o.Key)
		}
	}
	hist, err := st.List(t.Context(), "history/agent-a/a/")
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 1 {
		t.Errorf("history/agent-a/a holds %d objects, want 1 revision", len(hist))
	}
}

// TestRevisionsDoNotWrite holds that listing history is a read: it does not
// create a notebook, and it reports no revisions for one never written.
func TestRevisionsDoNotWrite(t *testing.T) {
	svc, _ := newService(t)

	revs, err := svc.Revisions(t.Context(), nb, "nothing-here")
	if err != nil {
		t.Fatalf("Revisions of an unwritten note: %v", err)
	}
	if len(revs) != 0 {
		t.Errorf("Revisions = %d, want none", len(revs))
	}

	other, err := svc.Revisions(t.Context(), "no-such-notebook", "a")
	if !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("Revisions of a missing notebook = %v, want ErrNotFound", err)
	}
	if other != nil {
		t.Errorf("Revisions of a missing notebook = %v, want nil", other)
	}
}

// TestHistorySurvivesAStoreReopen holds that another process, which has none
// of the service's caches, sees the same revisions.
func TestHistorySurvivesAStoreReopen(t *testing.T) {
	svc, dir := newService(t)
	first := write(t, svc, "shared", "Before.\n")
	write(t, svc, "shared", "After.\n")

	st, err := store.OpenFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	// A fixed clock, so the revision's timestamp is not the wall clock.
	fresh := notebook.NewService(st, notebook.WithClock(func() time.Time { return testNow.Add(time.Hour) }))
	revs, err := fresh.Revisions(t.Context(), nb, "shared")
	if err != nil {
		t.Fatalf("Revisions from a second service: %v", err)
	}
	if len(revs) != 1 || revs[0].Version != first.Version {
		t.Fatalf("Revisions = %v, want the one written by the first service", revs)
	}
	n, err := fresh.Revision(t.Context(), nb, "shared", first.Version)
	if err != nil {
		t.Fatalf("Revision from a second service: %v", err)
	}
	if n.Body != "Before.\n" {
		t.Errorf("body = %q, want %q", n.Body, "Before.\n")
	}
}
