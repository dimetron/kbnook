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
	t.Run("a note must contain most of the terms", func(t *testing.T) {
		hits := search("billing rollback ada")
		if len(hits) != 1 || hits[0].Note.ID != "people/ada" {
			t.Fatalf("hits = %v; want only people/ada, the one note with two of the three terms", hitIDs(hits))
		}
		if got := hits[0].MatchedTerms; !slices.Equal(got, []string{"billing", "ada"}) {
			t.Errorf("MatchedTerms = %v, want [billing ada]", got)
		}
	})
	t.Run("a note with fewer terms stays when they are the telling ones", func(t *testing.T) {
		svc, _ := newService(t)
		write(t, svc, "refunds", "Refunds: finance approves each refund.\n", func(p *notebook.WriteParams) { p.Title = ptr("Refund policy") })
		write(t, svc, "journal", "The team shall ship before Friday, whoever is around.\n"+strings.Repeat("Nothing else of note happened. ", 20))
		for _, id := range []string{"a", "b", "c"} {
			write(t, svc, id, "Something else entirely.\n")
		}
		hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: "refund team ship around"})
		if err != nil || !slices.Contains(hitIDs(hits), "refunds") {
			t.Errorf("hits = %v, err %v; journal holds three of the four terms and must not hide refunds, which is about the fourth", hitIDs(hits), err)
		}
	})
	t.Run("function words are not terms", func(t *testing.T) {
		for _, tc := range []struct {
			query string
			terms []string
		}{
			{"Who is it that owns the billing?", []string{"owns", "billing?"}},
			{"what's billing", []string{"billing"}},
			{"Billing's owns?", []string{"billing's", "owns?"}},        // a possessive finds the word itself
			{`"the billing service"`, []string{"the billing service"}}, // quoted: as typed
		} {
			hits := search(tc.query)
			if len(hits) == 0 || hits[0].Note.ID != "people/ada" || !slices.Equal(hits[0].MatchedTerms, tc.terms) {
				t.Errorf("Search(%q) = %+v; want people/ada first, matching %v", tc.query, hits, tc.terms)
			}
		}
	})
	t.Run("a query of only function words, or a name in capitals, is searched as typed", func(t *testing.T) {
		svc, _ := newService(t)
		write(t, svc, "it", "The IT department.\n")
		write(t, svc, "who", "Work from the WHO.\n")
		for query, want := range map[string]notebook.NoteID{"it": "it", "IT department": "it", "who": "who", "from the WHO": "who", "what is WHO's": "who", "what is IT’s": "it"} {
			hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: query})
			if err != nil || len(hits) == 0 || hits[0].Note.ID != want {
				t.Errorf("Search(%q) = %v, err %v; want %s first", query, hitIDs(hits), err, want)
			}
		}
	})
	t.Run("a negation is a term", func(t *testing.T) {
		svc, _ := newService(t)
		write(t, svc, "limits", "Users can't delete a notebook.\n")
		for _, query := range []string{"users can't delete", "users can’t delete"} {
			hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: query})
			if err != nil || len(hits) != 1 || len(hits[0].MatchedTerms) != 3 {
				t.Errorf("Search(%q) = %+v, err %v; want limits, matching all three words", query, hits, err)
			}
		}
	})
	t.Run("a word asked for by name counts even after the same word in passing", func(t *testing.T) {
		svc, _ := newService(t)
		write(t, svc, "who", "The WHO gives grants.\n")
		write(t, svc, "lab", "A study of lab research and what it funds.\n")
		for _, query := range []string{"who funds WHO research", "WHO research who funds", `who funds "who" research`} {
			hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: query})
			if err != nil || !slices.Contains(hitIDs(hits), "who") {
				t.Errorf("Search(%q) = %v, err %v; want who among them", query, hitIDs(hits), err)
			}
		}
	})
	t.Run("partial matches are returned when no note has enough terms", func(t *testing.T) {
		hits := search("billing checklist")
		if len(hits) != 2 {
			t.Fatalf("hits = %v; want both notes that hold one term each", hitIDs(hits))
		}
		for _, h := range hits {
			if len(h.MatchedTerms) != 1 || h.Score <= 0 || h.Score >= 1 {
				t.Errorf("%s: MatchedTerms %v, Score %v; want one term and a score between 0 and 1", h.Note.ID, h.MatchedTerms, h.Score)
			}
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

// TestSearchRanking holds the ranking to a fixed set of queries over one
// notebook: the note a query is about must come first.
func TestSearchRanking(t *testing.T) {
	svc, _ := newService(t)
	titled := func(title string) func(*notebook.WriteParams) {
		return func(p *notebook.WriteParams) { p.Title = &title }
	}
	write(t, svc, "services/billing", "Billing retries a failed charge three times, then pages the on-call. See [the gateway](/services/gateway.md).\n", titled("Billing service"))
	write(t, svc, "services/gateway", "The gateway routes every request. It is deployed from the platform repo and stores sessions in RustFS.\n", titled("Gateway"))
	write(t, svc, "services/search", "Search calls writeIndex after each change and note_search reads it. The gateway is in front, see [gateway](/services/gateway.md).\n", titled("Search service"))
	write(t, svc, "runbooks/deploy", "Deploying: run the pipeline, watch the gateway, roll back on errors. More in [gateway](/services/gateway.md).\n", titled("How to deploy"))
	write(t, svc, "journal/week-50", strings.Repeat("This week the gateway work went on and nothing else of note happened. ", 40)+"One charge was retried.\n", titled("Week 50"))
	write(t, svc, "decisions/storage", "We keep notes as plain files. An S3Store and a file store both implement the Store interface.\n", titled("Storage"))

	for _, tc := range []struct {
		name, query, want string
	}{
		{"a rare word beats a common one", "gateway retries", "services/billing"},
		{"endings are folded", "retry", "services/billing"},
		{"endings are folded both ways", "deploys", "runbooks/deploy"},
		{"an identifier is found by a part", "index", "services/search"},
		{"an identifier is found by its snake_case parts", "note search", "services/search"},
		{"an identifier written apart or together", "rustfs", "services/gateway"},
		{"an identifier typed in camelCase", "RustFS", "services/gateway"},
		{"the title that is the query comes first", "gateway", "services/gateway"},
		{"a short note about the term beats a long one mentioning it", "charge", "services/billing"},
		{"a phrase", `"roll back on errors"`, "runbooks/deploy"},
		{"a question with incidental words", "how is the gateway deployed from the repo", "services/gateway"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits, _, err := svc.Search(t.Context(), nb, notebook.SearchParams{Query: tc.query})
			if err != nil {
				t.Fatal(err)
			}
			if len(hits) == 0 || hits[0].Note.ID != notebook.NoteID(tc.want) {
				t.Errorf("Search(%q) = %v; want %s first", tc.query, hitIDs(hits), tc.want)
			}
		})
	}

	t.Run("a word is not found inside another", func(t *testing.T) {
		if hits, _, _ := svc.Search(t.Context(), nb, notebook.SearchParams{Query: "gate"}); len(hits) != 0 {
			t.Errorf("Search(gate) = %v; want none", hitIDs(hits))
		}
	})
	t.Run("the title that is the query scores 1", func(t *testing.T) {
		hits, _, _ := svc.Search(t.Context(), nb, notebook.SearchParams{Query: "billing service"})
		if len(hits) == 0 || hits[0].Note.ID != "services/billing" || hits[0].Score != 1 {
			t.Errorf("hits = %v, first score %v; want services/billing at 1", hitIDs(hits), hits[0].Score)
		}
	})
	t.Run("backlinks break a tie", func(t *testing.T) {
		svc, _ := newService(t)
		write(t, svc, "a", "The kestrel protocol.\n")
		write(t, svc, "b", "The kestrel protocol.\n")
		write(t, svc, "c", "See [b](/b.md).\n")
		hits, _, _ := svc.Search(t.Context(), nb, notebook.SearchParams{Query: "kestrel"})
		if len(hits) != 2 || hits[0].Note.ID != "b" || hits[0].Score <= hits[1].Score {
			t.Errorf("hits = %v; want b, which another note links to, above a", hitIDs(hits))
		}
	})
	t.Run("the range cites an identifier", func(t *testing.T) {
		hits, _, _ := svc.Search(t.Context(), nb, notebook.SearchParams{Query: "writeindex"})
		if len(hits) != 1 {
			t.Fatalf("hits = %v; want services/search", hitIDs(hits))
		}
		if got := hits[0].Note.Body[hits[0].Start:hits[0].End]; got != "writeIndex" {
			t.Errorf("Body[Start:End] = %q, want writeIndex", got)
		}
	})
}

func TestSearchNotebooks(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	if _, err := svc.CreateNotebook(ctx, "team", "Team", ""); err != nil {
		t.Fatal(err)
	}
	write(t, svc, "mine", "My notes on the kestrel protocol.\n")
	body := "The kestrel protocol, in full.\n"
	if _, _, err := svc.WriteNote(ctx, "team", notebook.WriteParams{ID: "kestrel", Title: ptr("Kestrel protocol"), Body: &body, Change: notebook.Change{Actor: "test/1"}}); err != nil {
		t.Fatal(err)
	}

	t.Run("hits from every notebook, each naming its own", func(t *testing.T) {
		hits, _, err := svc.SearchNotebooks(ctx, []notebook.NotebookID{nb, "team", nb}, notebook.SearchParams{Query: "kestrel protocol"})
		if err != nil || len(hits) != 2 {
			t.Fatalf("hits = %v, err %v; want one from each notebook", hitIDs(hits), err)
		}
		if hits[0].Notebook != "team" || hits[0].Note.ID != "kestrel" || hits[1].Notebook != nb || hits[1].Note.ID != "mine" {
			t.Errorf("hits = %s:%s, %s:%s; want team:kestrel, whose title is the query, then agent-a:mine",
				hits[0].Notebook, hits[0].Note.ID, hits[1].Notebook, hits[1].Note.ID)
		}
	})
	t.Run("pages run across notebooks", func(t *testing.T) {
		nbs := []notebook.NotebookID{nb, "team"}
		first, next, err := svc.SearchNotebooks(ctx, nbs, notebook.SearchParams{Query: "kestrel", Page: notebook.Page{Limit: 1}})
		if err != nil || len(first) != 1 || next == "" {
			t.Fatalf("first page = %v, next %q, err %v", hitIDs(first), next, err)
		}
		second, next, err := svc.SearchNotebooks(ctx, nbs, notebook.SearchParams{Query: "kestrel", Page: notebook.Page{Limit: 1, Cursor: next}})
		if err != nil || len(second) != 1 || next != "" || second[0].Notebook == first[0].Notebook {
			t.Errorf("second page = %v, next %q, err %v; want the other notebook's note and no further page", hitIDs(second), next, err)
		}
	})
	t.Run("a missing notebook is an error", func(t *testing.T) {
		if _, _, err := svc.SearchNotebooks(ctx, []notebook.NotebookID{nb, "nowhere"}, notebook.SearchParams{Query: "kestrel"}); !errors.Is(err, notebook.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
	t.Run("more than eight notebooks is refused", func(t *testing.T) {
		nbs := make([]notebook.NotebookID, notebook.MaxSearchNotebooks+1)
		for i := range nbs {
			nbs[i] = notebook.NotebookID(fmt.Sprintf("n%d", i))
		}
		var invalid *notebook.ValidationError
		if _, _, err := svc.SearchNotebooks(ctx, nbs, notebook.SearchParams{Query: "kestrel"}); !errors.As(err, &invalid) || invalid.Field != "notebooks" {
			t.Errorf("err = %v, want a validation error on notebooks", err)
		}
	})
}

func TestSimilar(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	titled := func(title, desc string) func(*notebook.WriteParams) {
		return func(p *notebook.WriteParams) { p.Title, p.Description = &title, &desc }
	}
	write(t, svc, "services/billing", "Retries three times.\n", titled("Billing retry policy", "How billing retries a failed charge."))
	write(t, svc, "services/gateway", "Routes requests.\n", titled("Gateway", "What the gateway does."))
	write(t, svc, "people/ada", "Owns billing.\n", titled("Ada", "Who Ada is."))

	similar := func(n notebook.Note) []notebook.NoteID {
		t.Helper()
		hits, err := svc.Similar(ctx, nb, n)
		if err != nil {
			t.Fatal(err)
		}
		return hitIDs(hits)
	}
	t.Run("a note about the same thing under another ID", func(t *testing.T) {
		n := write(t, svc, "billing/retries", "Three attempts.\n", titled("Retry policy of billing", "Billing retries failed charges."))
		if got := similar(n); !slices.Equal(got, []notebook.NoteID{"services/billing"}) {
			t.Errorf("Similar = %v, want only services/billing, and never the note itself", got)
		}
	})
	t.Run("a note about something new", func(t *testing.T) {
		n := write(t, svc, "zebra", "Stripes.\n", titled("Zebra crossing rules", "When pedestrians go first."))
		if got := similar(n); len(got) != 0 {
			t.Errorf("Similar = %v, want none", got)
		}
	})
	t.Run("at most three", func(t *testing.T) {
		for _, id := range []string{"k1", "k2", "k3", "k4"} {
			write(t, svc, id, "x\n", titled("Kestrel protocol", ""))
		}
		n := write(t, svc, "k5", "x\n", titled("Kestrel protocol", ""))
		if got := similar(n); len(got) != notebook.MaxSimilar {
			t.Errorf("Similar = %v, want %d notes", got, notebook.MaxSimilar)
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

// Every operation on a notebook that was never created says so, by
// ErrNotFound and by name, so the caller knows to create it first.
func TestUnknownNotebook(t *testing.T) {
	svc, _ := newService(t)
	const ghost = notebook.NotebookID("ghost")
	body := "x"
	for _, tc := range []struct {
		name string
		do   func() error
	}{
		{"Note", func() error { _, err := svc.Note(t.Context(), ghost, "a"); return err }},
		{"WriteNote", func() error {
			_, _, err := svc.WriteNote(t.Context(), ghost, notebook.WriteParams{ID: "a", Body: &body})
			return err
		}},
		{"EditNote", func() error {
			_, err := svc.EditNote(t.Context(), ghost, notebook.EditParams{ID: "a", New: "x"})
			return err
		}},
		{"DeleteNote", func() error { return svc.DeleteNote(t.Context(), ghost, "a", notebook.Change{}) }},
		{"ListNotes", func() error { _, _, err := svc.ListNotes(t.Context(), ghost, notebook.ListParams{}); return err }},
		{"Search", func() error {
			_, _, err := svc.Search(t.Context(), ghost, notebook.SearchParams{Query: "x"})
			return err
		}},
		{"Graph", func() error { _, _, err := svc.Graph(t.Context(), ghost, notebook.Note{ID: "a"}); return err }},
		{"Similar", func() error {
			_, err := svc.Similar(t.Context(), ghost, notebook.Note{ID: "a", Title: "Deploy plan"})
			return err
		}},
		{"CreateADR", func() error {
			_, err := svc.CreateADR(t.Context(), ghost, notebook.ADRParams{Title: "T", Decision: "D"})
			return err
		}},
		{"SetADRStatus", func() error {
			_, err := svc.SetADRStatus(t.Context(), ghost, "1", notebook.ADRAccepted, notebook.Change{})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.do()
			if !errors.Is(err, notebook.ErrNotFound) || !strings.Contains(err.Error(), `"ghost"`) {
				t.Errorf("error = %v, want ErrNotFound naming the notebook", err)
			}
		})
	}
}

// index.md and log.md belong to the server: they can be read but not
// written, edited or deleted, at the root or in a directory.
func TestReservedIDsAreReadOnly(t *testing.T) {
	svc, _ := newService(t)
	body := "x"
	for _, id := range []notebook.NoteID{"index", "log", "dir/index", "dir/log"} {
		checks := map[string]error{}
		_, _, checks["WriteNote"] = svc.WriteNote(t.Context(), nb, notebook.WriteParams{ID: id, Body: &body})
		_, checks["EditNote"] = svc.EditNote(t.Context(), nb, notebook.EditParams{ID: id, New: "x"})
		checks["DeleteNote"] = svc.DeleteNote(t.Context(), nb, id, notebook.Change{})
		for op, err := range checks {
			var ve *notebook.ValidationError
			if !errors.As(err, &ve) || ve.Field != "id" || !strings.Contains(err.Error(), "read-only") && !strings.Contains(err.Error(), "cannot be deleted") {
				t.Errorf("%s(%q) error = %v, want an id ValidationError saying it is server-maintained", op, id, err)
			}
		}
	}
	if _, err := svc.Note(t.Context(), nb, "index"); err != nil && !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("reading the index: %v", err)
	}
}

func TestEditNoteBodyLimit(t *testing.T) {
	svc, _ := newService(t)
	write(t, svc, "big", strings.Repeat("x", notebook.MaxBodyBytes-1)+"\n") // exactly at the limit
	_, err := svc.EditNote(t.Context(), nb, notebook.EditParams{ID: "big", New: "y"})
	var ve *notebook.ValidationError
	if !errors.As(err, &ve) || ve.Field != "new_text" || !strings.Contains(err.Error(), "start a new note") {
		t.Fatalf("error = %v, want a new_text ValidationError telling the caller to start a new note", err)
	}
	n, err := svc.Note(t.Context(), nb, "big")
	if err != nil || len(n.Body) != notebook.MaxBodyBytes {
		t.Errorf("the note changed: %d bytes, %v", len(n.Body), err)
	}
}

func TestWriteNoteVersionOfAMissingNote(t *testing.T) {
	svc, _ := newService(t)
	body := "x"
	_, _, err := svc.WriteNote(t.Context(), nb, notebook.WriteParams{ID: "never", Body: &body, IfVersion: "v1"})
	if !errors.Is(err, notebook.ErrConflict) || !strings.Contains(err.Error(), "no longer exists") {
		t.Errorf("error = %v, want ErrConflict saying the note no longer exists", err)
	}
	if _, err := svc.Note(t.Context(), nb, "never"); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("a refused write created the note: %v", err)
	}
}

func TestWriteNoteIgnoresBlankTags(t *testing.T) {
	svc, _ := newService(t)
	n := write(t, svc, "tagged", "x", func(p *notebook.WriteParams) { p.Tags = []string{" ", "Ops", ""} })
	if want := []string{"ops"}; !slices.Equal(n.Tags, want) {
		t.Errorf("tags = %v, want %v", n.Tags, want)
	}
}

func TestSimilarWithoutWords(t *testing.T) {
	svc, _ := newService(t)
	write(t, svc, "a", "x")
	// A title of punctuation has nothing to compare, so there is nothing to
	// report, whatever the notebook holds.
	hits, err := svc.Similar(t.Context(), nb, notebook.Note{ID: "b", Title: `"!!" -- ?`})
	if err != nil || len(hits) != 0 {
		t.Errorf("Similar = %v, %v; want no hits and no error", hitIDs(hits), err)
	}
}
