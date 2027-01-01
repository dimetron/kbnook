package notebook_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIndexIsCurrent: a note that was copied into the bundle without kbnook
// is in the index at once, and reading the index writes nothing (ADR 15).
func TestIndexIsCurrent(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "First.\n")
	bundle := filepath.Join(dir, "bundles", string(nb))
	before, err := os.ReadFile(filepath.Join(bundle, "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := svc.Note(t.Context(), nb, "index"); err != nil || n.Version == "" {
		t.Fatalf("index = version %q, %v; want the stored one", n.Version, err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "copied.md"), []byte("---\ntype: Note\ntitle: Copied in\n---\n\nSecond.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := svc.Note(t.Context(), nb, "index")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(n.Body, "[Copied in](copied.md)") || n.Version != "" {
		t.Errorf("index has version %q and body\n%s\nwant the copied note and no version", n.Version, n.Body)
	}
	after, err := os.ReadFile(filepath.Join(bundle, "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("reading the index changed index.md")
	}
}

// TestIndexAfterTheLastNoteIsRemoved: a bundle whose only note was deleted
// without kbnook has an empty index, not the one that still lists the note.
func TestIndexAfterTheLastNoteIsRemoved(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "First.\n")
	if err := os.Remove(filepath.Join(dir, "bundles", string(nb), "a.md")); err != nil {
		t.Fatal(err)
	}
	n, err := svc.Note(t.Context(), nb, "index")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(n.Body, "a.md") || n.Version != "" {
		t.Errorf("index has version %q and body\n%s\nwant no notes and no version", n.Version, n.Body)
	}
}

// TestIndexWithEditedFrontmatter: an index is the server's as a whole, so one
// whose frontmatter was edited is not returned as if it were the stored one.
func TestIndexWithEditedFrontmatter(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "First.\n")
	file := filepath.Join(dir, "bundles", string(nb), "index.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "---\n", "---\ntitle: Obsolete\n", 1)
	if err := os.WriteFile(file, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := svc.Note(t.Context(), nb, "index")
	if err != nil {
		t.Fatal(err)
	}
	if n.Title == "Obsolete" || n.Version != "" {
		t.Errorf("index has title %q and version %q, want neither from the edited file", n.Title, n.Version)
	}
}

// TestIndexHasTheTitleOfNow: a running server that knows the notebook sees a
// title that was changed beside it, when it returns the index and when it
// writes one.
func TestIndexHasTheTitleOfNow(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "First.\n")
	old, err := svc.Notebook(t.Context(), nb)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join("notebooks", string(nb)+".json"), filepath.Join("bundles", string(nb), "index.md")} {
		file = filepath.Join(dir, file)
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.ReplaceAll(string(data), old.Title, "Renamed")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	index := func() string {
		t.Helper()
		n, err := svc.Note(t.Context(), nb, "index")
		if err != nil {
			t.Fatal(err)
		}
		if n.Version == "" {
			t.Error("the stored index is taken for an old one")
		}
		return n.Body
	}
	if got := index(); !strings.Contains(got, "# Renamed\n") {
		t.Errorf("index read:\n%s\nwant the new title", got)
	}
	write(t, svc, "b", "Second.\n")
	if data, err := os.ReadFile(filepath.Join(dir, "bundles", string(nb), "index.md")); err != nil || !strings.Contains(string(data), "# Renamed\n") {
		t.Errorf("index written (%v):\n%s\nwant the new title", err, data)
	}
}
