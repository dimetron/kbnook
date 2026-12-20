package notebook_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

var testNow = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

const nb = notebook.NotebookID("agent-a")

// newService returns a service on a real filesystem store in a temp
// directory, with a fixed clock and the notebook "agent-a" created.
func newService(t *testing.T) (*notebook.Service, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.OpenFS(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	svc := notebook.NewService(st, notebook.WithClock(func() time.Time { return testNow }))
	if _, err := svc.CreateNotebook(t.Context(), nb, "Agent A", ""); err != nil {
		t.Fatalf("create notebook: %v", err)
	}
	return svc, dir
}

func ptr[T any](v T) *T { return &v }

func write(t *testing.T, svc *notebook.Service, id, body string, edit ...func(*notebook.WriteParams)) notebook.Note {
	t.Helper()
	p := notebook.WriteParams{ID: notebook.NoteID(id), Body: &body, Change: notebook.Change{Actor: "test/1"}}
	for _, e := range edit {
		e(&p)
	}
	n, _, err := svc.WriteNote(t.Context(), nb, p)
	if err != nil {
		t.Fatalf("write note %q: %v", id, err)
	}
	return n
}

func readFile(t *testing.T, dir string, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{dir}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNotebooks(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()

	if _, err := svc.CreateNotebook(ctx, nb, "again", ""); !errors.Is(err, notebook.ErrConflict) {
		t.Errorf("creating an existing notebook: error = %v, want ErrConflict", err)
	}
	if _, err := svc.Notebook(ctx, "nope"); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("getting a missing notebook: error = %v, want ErrNotFound", err)
	}
	got, err := svc.EnsureNotebook(ctx, "agent-b")
	if err != nil || got.ID != "agent-b" || got.Title != "agent-b" {
		t.Errorf("EnsureNotebook(new) = %+v, %v; want a notebook titled by its ID", got, err)
	}
	if got, err := svc.EnsureNotebook(ctx, nb); err != nil || got.Title != "Agent A" {
		t.Errorf("EnsureNotebook(existing) = %+v, %v; want the existing notebook untouched", got, err)
	}
	nbs, next, err := svc.Notebooks(ctx, notebook.Page{})
	if err != nil || next != "" || len(nbs) != 2 || nbs[0].ID != "agent-a" || nbs[1].ID != "agent-b" {
		t.Errorf("Notebooks = %+v, next %q, err %v; want agent-a then agent-b", nbs, next, err)
	}
}

func TestNotebooksAreIsolated(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	if _, err := svc.CreateNotebook(ctx, "agent-b", "", ""); err != nil {
		t.Fatal(err)
	}
	write(t, svc, "secret", "the launch code is swordfish")

	if _, err := svc.Note(ctx, "agent-b", "secret"); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("reading agent-a's note through agent-b: error = %v, want ErrNotFound", err)
	}
	if hits, _, err := svc.Search(ctx, "agent-b", notebook.SearchParams{Query: "swordfish"}); err != nil || len(hits) != 0 {
		t.Errorf("searching agent-b found agent-a's note: %v, %v", hits, err)
	}
	if notes, _, err := svc.ListNotes(ctx, "agent-b", notebook.ListParams{}); err != nil || len(notes) != 0 {
		t.Errorf("listing agent-b shows agent-a's notes: %v, %v", notes, err)
	}
	if _, _, err := svc.WriteNote(ctx, "ghost", notebook.WriteParams{ID: "x", Body: ptr("b")}); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("writing to a notebook that was never created: error = %v, want ErrNotFound", err)
	}
}

func TestWriteNote(t *testing.T) {
	svc, dir := newService(t)
	ctx := t.Context()

	n := write(t, svc, "projects/kbnook", "# KBnoOK server\n\nGo.\n", func(p *notebook.WriteParams) {
		p.Description = ptr("What kbnook is.\nSecond line.")
		p.Tags = []string{"Go", "mcp", "go"}
		p.StaleAfter = ptr(testNow.Add(time.Hour))
	})
	if n.Title != "KBnoOK server" {
		t.Errorf("title = %q, want it derived from the first heading", n.Title)
	}
	if n.Type != notebook.DefaultType || n.Description != "What kbnook is. Second line." {
		t.Errorf("type %q description %q; want the default type and a one-line description", n.Type, n.Description)
	}
	if want := []string{"go", "mcp"}; !slices.Equal(n.Tags, want) {
		t.Errorf("tags = %v, want %v (lowercased, de-duplicated, sorted)", n.Tags, want)
	}
	if n.GeneratedBy != "test/1" || !n.Updated.Equal(testNow) {
		t.Errorf("generated = %q at %v, want test/1 at %v", n.GeneratedBy, n.Updated, testNow)
	}
	if n.Stale(testNow) || !n.Stale(testNow.Add(time.Hour)) {
		t.Errorf("Stale: want false before stale_after and true from it on")
	}

	file := readFile(t, dir, "bundles", "agent-a", "projects", "kbnook.md")
	if !strings.HasPrefix(file, "---\ntype: Note\n") || !strings.Contains(file, "stale_after: 2026-12-20T11:00:00Z\n") {
		t.Errorf("stored file is not an OKF concept document:\n%s", file)
	}

	t.Run("update keeps what is omitted", func(t *testing.T) {
		got, created, err := svc.WriteNote(ctx, nb, notebook.WriteParams{ID: "projects/kbnook", Status: ptr(notebook.StatusDeprecated)})
		if err != nil || created {
			t.Fatalf("WriteNote = created %v, err %v", created, err)
		}
		if got.Body != n.Body || got.Title != n.Title || !slices.Equal(got.Tags, n.Tags) || got.Status != notebook.StatusDeprecated {
			t.Errorf("metadata-only update changed more than the status: %+v", got)
		}
	})
	t.Run("create_only refuses an existing note", func(t *testing.T) {
		_, _, err := svc.WriteNote(ctx, nb, notebook.WriteParams{ID: "projects/kbnook", Body: ptr("x"), CreateOnly: true})
		if !errors.Is(err, notebook.ErrConflict) {
			t.Errorf("error = %v, want ErrConflict", err)
		}
	})
	t.Run("if_version refuses a stale version", func(t *testing.T) {
		_, _, err := svc.WriteNote(ctx, nb, notebook.WriteParams{ID: "projects/kbnook", Body: ptr("x"), IfVersion: n.Version})
		if !errors.Is(err, notebook.ErrConflict) {
			t.Errorf("error = %v, want ErrConflict (the note changed since n.Version)", err)
		}
		cur, _ := svc.Note(ctx, nb, "projects/kbnook")
		if _, _, err := svc.WriteNote(ctx, nb, notebook.WriteParams{ID: "projects/kbnook", Body: ptr("x"), IfVersion: cur.Version}); err != nil {
			t.Errorf("write with the current version: %v", err)
		}
	})
	t.Run("rejected arguments", func(t *testing.T) {
		big := strings.Repeat("x", notebook.MaxBodyBytes+1)
		tests := []struct {
			name string
			p    notebook.WriteParams
		}{
			{"create without body", notebook.WriteParams{ID: "new"}},
			{"reserved index", notebook.WriteParams{ID: "index", Body: ptr("x")}},
			{"reserved nested log", notebook.WriteParams{ID: "sub/log", Body: ptr("x")}},
			{"body too large", notebook.WriteParams{ID: "big", Body: &big}},
			{"tag with punctuation", notebook.WriteParams{ID: "t", Body: ptr("x"), Tags: []string{"a,b"}}},
		}
		for _, tt := range tests {
			_, _, err := svc.WriteNote(ctx, nb, tt.p)
			if _, ok := errors.AsType[*notebook.ValidationError](err); !ok {
				t.Errorf("%s: error = %v, want a *ValidationError", tt.name, err)
			}
		}
	})
}

func TestEditNote(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		edit    notebook.EditParams
		want    string
		wantErr bool
	}{
		{"replace unique text", "alpha beta\n", notebook.EditParams{Old: "beta", New: "gamma"}, "alpha gamma\n", false},
		{"delete text", "alpha beta\n", notebook.EditParams{Old: " beta"}, "alpha\n", false},
		{"append", "one\n", notebook.EditParams{New: "two\n"}, "one\ntwo\n", false},
		{"replace all", "a a a\n", notebook.EditParams{Old: "a", New: "b", ReplaceAll: true}, "b b b\n", false},
		{"ambiguous without replace_all", "a a a\n", notebook.EditParams{Old: "a", New: "b"}, "", true},
		{"old text absent", "alpha\n", notebook.EditParams{Old: "omega", New: "x"}, "", true},
		{"nothing to do", "alpha\n", notebook.EditParams{}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, _ := newService(t)
			write(t, svc, "n", tt.body)
			tt.edit.ID = "n"
			got, err := svc.EditNote(t.Context(), nb, tt.edit)
			if tt.wantErr {
				if _, ok := errors.AsType[*notebook.ValidationError](err); !ok {
					t.Fatalf("error = %v, want a *ValidationError", err)
				}
				if cur, _ := svc.Note(t.Context(), nb, "n"); cur.Body != tt.body {
					t.Errorf("a rejected edit changed the body to %q", cur.Body)
				}
				return
			}
			if err != nil || got.Body != tt.want {
				t.Errorf("EditNote body = %q, err %v; want %q", got.Body, err, tt.want)
			}
		})
	}

	t.Run("missing note", func(t *testing.T) {
		svc, _ := newService(t)
		if _, err := svc.EditNote(t.Context(), nb, notebook.EditParams{ID: "nope", New: "x"}); !errors.Is(err, notebook.ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})
}

func TestConcurrentAppendsAllLand(t *testing.T) {
	svc, _ := newService(t)
	write(t, svc, "journal", "start\n")

	const writers = 4 // within the retry budget, so no append may be lost
	var wg sync.WaitGroup
	errs := make([]error, writers)
	for i := range writers {
		wg.Go(func() {
			_, errs[i] = svc.EditNote(t.Context(), nb, notebook.EditParams{ID: "journal", New: fmt.Sprintf("entry %d\n", i)})
		})
	}
	wg.Wait()

	n, err := svc.Note(t.Context(), nb, "journal")
	if err != nil {
		t.Fatal(err)
	}
	for i, err := range errs {
		if err != nil {
			if !errors.Is(err, notebook.ErrConflict) {
				t.Errorf("writer %d: %v", i, err)
			}
			continue // gave up after retries and said so; nothing was lost silently
		}
		if !strings.Contains(n.Body, fmt.Sprintf("entry %d\n", i)) {
			t.Errorf("writer %d reported success but its entry is missing from:\n%s", i, n.Body)
		}
	}
}

func TestDeleteNote(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	write(t, svc, "gone", "x")

	if err := svc.DeleteNote(ctx, nb, "gone", notebook.Change{}); err != nil {
		t.Fatalf("DeleteNote: %v", err)
	}
	if _, err := svc.Note(ctx, nb, "gone"); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("reading a deleted note: error = %v, want ErrNotFound", err)
	}
	if err := svc.DeleteNote(ctx, nb, "gone", notebook.Change{}); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("deleting twice: error = %v, want ErrNotFound", err)
	}
	if notes, _, _ := svc.ListNotes(ctx, nb, notebook.ListParams{}); len(notes) != 0 {
		t.Errorf("deleted note still listed: %v", notes)
	}
}

func TestListNotes(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	write(t, svc, "b", "x", func(p *notebook.WriteParams) { p.Tags = []string{"red"} })
	write(t, svc, "a", "x", func(p *notebook.WriteParams) { p.Type = ptr("Playbook") })
	write(t, svc, "dir/c", "x", func(p *notebook.WriteParams) { p.Tags = []string{"red", "blue"} })

	ids := func(p notebook.ListParams) string {
		t.Helper()
		notes, _, err := svc.ListNotes(ctx, nb, p)
		if err != nil {
			t.Fatalf("ListNotes(%+v): %v", p, err)
		}
		var out []string
		for _, n := range notes {
			out = append(out, string(n.ID))
		}
		return strings.Join(out, " ")
	}
	tests := []struct {
		name string
		p    notebook.ListParams
		want string
	}{
		{"all, sorted by ID", notebook.ListParams{}, "a b dir/c"},
		{"prefix", notebook.ListParams{Prefix: "dir/"}, "dir/c"},
		{"tag", notebook.ListParams{Tag: "RED"}, "b dir/c"},
		{"type, case-insensitive", notebook.ListParams{Type: "playbook"}, "a"},
		{"no match", notebook.ListParams{Tag: "green"}, ""},
	}
	for _, tt := range tests {
		if got := ids(tt.p); got != tt.want {
			t.Errorf("%s: IDs = %q, want %q", tt.name, got, tt.want)
		}
	}

	t.Run("pages", func(t *testing.T) {
		first, next, err := svc.ListNotes(ctx, nb, notebook.ListParams{Page: notebook.Page{Limit: 2}})
		if err != nil || len(first) != 2 || next == "" {
			t.Fatalf("first page = %d notes, next %q, err %v; want 2 notes and a cursor", len(first), next, err)
		}
		rest, next, err := svc.ListNotes(ctx, nb, notebook.ListParams{Page: notebook.Page{Limit: 2, Cursor: next}})
		if err != nil || len(rest) != 1 || rest[0].ID != "dir/c" || next != "" {
			t.Errorf("second page = %v, next %q, err %v; want only dir/c and no cursor", rest, next, err)
		}
		if _, _, err := svc.ListNotes(ctx, nb, notebook.ListParams{Page: notebook.Page{Cursor: "bogus"}}); err == nil {
			t.Errorf("a made-up cursor was accepted")
		}
	})
}

func TestSearch(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	write(t, svc, "deploy/rollback", "Intro paragraph.\n\nTo roll back, run the Rollback Plan script and page the on-call.\n",
		func(p *notebook.WriteParams) { p.Title = ptr("Rollback plan") })
	write(t, svc, "deploy/checklist", "Before a deploy: tests green. Mentions rollback once.\n")
	write(t, svc, "people/ada", "Ada owns the billing service.\n", func(p *notebook.WriteParams) { p.Tags = []string{"oncall"} })

	search := func(q string) []notebook.Hit {
		t.Helper()
		hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: q})
		if err != nil {
			t.Fatalf("Search(%q): %v", q, err)
		}
		return hits
	}

	t.Run("title match outranks body match", func(t *testing.T) {
		hits := search("rollback")
		if len(hits) != 2 || hits[0].Note.ID != "deploy/rollback" || hits[1].Note.ID != "deploy/checklist" {
			t.Fatalf("hits = %v; want deploy/rollback then deploy/checklist", hitIDs(hits))
		}
	})
	t.Run("the range cites the matched passage", func(t *testing.T) {
		hit := search(`"rollback plan"`)[0]
		if got := hit.Note.Body[hit.Start:hit.End]; got != "Rollback Plan" {
			t.Errorf("Body[Start:End] = %q, want the matched phrase \"Rollback Plan\"", got)
		}
		if !strings.Contains(hit.Snippet, "run the Rollback Plan script") {
			t.Errorf("snippet %q does not surround the match", hit.Snippet)
		}
	})
	t.Run("more matching terms rank first", func(t *testing.T) {
		hits := search("billing rollback ada")
		if len(hits) != 3 || hits[0].Note.ID != "people/ada" {
			t.Errorf("hits = %v; want people/ada first (two terms match)", hitIDs(hits))
		}
	})
	t.Run("tags match", func(t *testing.T) {
		if hits := search("oncall"); len(hits) != 1 || hits[0].Note.ID != "people/ada" {
			t.Errorf("hits = %v; want only people/ada", hitIDs(hits))
		}
	})
	t.Run("no match is empty, not an error", func(t *testing.T) {
		if hits := search("zebra"); len(hits) != 0 {
			t.Errorf("hits = %v; want none", hitIDs(hits))
		}
	})
	t.Run("empty query is rejected", func(t *testing.T) {
		if _, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: `  "" `}); err == nil {
			t.Errorf("an empty query was accepted")
		}
	})
	t.Run("sees a file edited outside the server", func(t *testing.T) {
		svc, dir := newService(t)
		write(t, svc, "n", "original\n")
		if hits, _, _ := svc.Search(ctx, nb, notebook.SearchParams{Query: "handwritten"}); len(hits) != 0 {
			t.Fatal("precondition: no hit before the edit")
		}
		path := filepath.Join(dir, "bundles", "agent-a", "n.md")
		if err := os.WriteFile(path, []byte("# By hand\n\nhandwritten text\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: "handwritten"})
		if err != nil || len(hits) != 1 || hits[0].Note.Title != "By hand" {
			t.Errorf("hits = %v, err %v; want the hand-edited note, titled from its heading", hitIDs(hits), err)
		}
	})
}

func hitIDs(hits []notebook.Hit) []notebook.NoteID {
	ids := make([]notebook.NoteID, len(hits))
	for i, h := range hits {
		ids[i] = h.Note.ID
	}
	return ids
}

func TestBundleIndexAndLog(t *testing.T) {
	svc, dir := newService(t)
	ctx := t.Context()
	write(t, svc, "readme", "x", func(p *notebook.WriteParams) {
		p.Title = ptr("Read [me]")
		p.Description = ptr("Start here.")
		p.Summary = "first note"
	})
	write(t, svc, "projects/kbnook", "x", func(p *notebook.WriteParams) { p.Title = ptr("KBnoOK") })
	if _, err := svc.EditNote(ctx, nb, notebook.EditParams{ID: "readme", New: "more", Change: notebook.Change{Actor: "test/1", Summary: "added more"}}); err != nil {
		t.Fatal(err)
	}
	write(t, svc, "tmp", "x")
	if err := svc.DeleteNote(ctx, nb, "tmp", notebook.Change{Summary: "obsolete"}); err != nil {
		t.Fatal(err)
	}

	wantIndex := `---
okf_version: "0.2"
---

# Agent A

* [Read (me)](readme.md) - Start here.

# projects

* [KBnoOK](projects/kbnook.md)
`
	if got := readFile(t, dir, "bundles", "agent-a", "index.md"); got != wantIndex {
		t.Errorf("index.md:\ngot:\n%s\nwant:\n%s", got, wantIndex)
	}

	wantLog := `# Agent A Update Log

## 2026-12-20
* **Deletion**: [tmp](/tmp.md) - obsolete (test/1)
* **Creation**: [tmp](/tmp.md) (test/1)
* **Update**: [Read (me)](/readme.md) - added more (test/1)
* **Creation**: [KBnoOK](/projects/kbnook.md) (test/1)
* **Creation**: [Read (me)](/readme.md) - first note (test/1)
`
	if got := readFile(t, dir, "bundles", "agent-a", "log.md"); got != wantLog {
		t.Errorf("log.md:\ngot:\n%s\nwant:\n%s", got, wantLog)
	}

	t.Run("index and log are readable as notes but not listed", func(t *testing.T) {
		idx, err := svc.Note(ctx, nb, "index")
		if err != nil || !strings.Contains(idx.Body, "[KBnoOK](projects/kbnook.md)") {
			t.Errorf("Note(index) = %q, %v", idx.Body, err)
		}
		notes, _, _ := svc.ListNotes(ctx, nb, notebook.ListParams{})
		if len(notes) != 2 {
			t.Errorf("ListNotes = %d notes, want 2 (index and log are not concepts)", len(notes))
		}
	})
}

// Every concept document the service writes must satisfy OKF v0.2 section 11:
// a parseable frontmatter block with a non-empty type.
func TestBundleIsOKFConformant(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "x")
	write(t, svc, "deep/er/b", "---\nnot: frontmatter\n---\n")
	if _, err := svc.CreateADR(t.Context(), nb, notebook.ADRParams{Title: "Use OKF", Decision: "We use OKF."}); err != nil {
		t.Fatal(err)
	}

	bundle := filepath.Join(dir, "bundles", "agent-a")
	concepts := 0
	err := filepath.WalkDir(bundle, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() == "index.md" || d.Name() == "log.md" {
			return nil
		}
		concepts++
		doc := readFile(t, path)
		front, _, ok := strings.Cut(strings.TrimPrefix(doc, "---\n"), "\n---\n")
		if !strings.HasPrefix(doc, "---\n") || !ok {
			t.Errorf("%s has no frontmatter block", path)
			return nil
		}
		if !strings.HasPrefix(front, "type: ") || strings.TrimSpace(strings.SplitN(front, "\n", 2)[0]) == "type:" {
			t.Errorf("%s frontmatter has no non-empty type:\n%s", path, front)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if concepts != 3 {
		t.Errorf("walked %d concept documents, want 3", concepts)
	}
	if n, _ := svc.Note(t.Context(), nb, "deep/er/b"); n.Body != "---\nnot: frontmatter\n---\n" {
		t.Errorf("a body that looks like frontmatter was not kept as body: %q", n.Body)
	}
}
