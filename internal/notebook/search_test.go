package notebook_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// TestSearchSeesEveryChange holds the word cache to the note's version: a
// search after a write, an edit, or a change made behind the service's back
// finds the new words and not the old ones.
func TestSearchSeesEveryChange(t *testing.T) {
	svc, dir := newService(t)
	ctx := t.Context()
	found := func(query string) bool {
		t.Helper()
		hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: query})
		if err != nil {
			t.Fatal(err)
		}
		return len(hits) > 0
	}

	write(t, svc, "a", "The walrus sleeps.\n")
	if !found("walrus") {
		t.Fatal("a written note is not found")
	}
	write(t, svc, "a", "The narwhal sleeps.\n")
	if found("walrus") || !found("narwhal") {
		t.Fatal("search after a rewrite sees the old body")
	}
	if _, err := svc.EditNote(ctx, nb, notebook.EditParams{ID: "a", Old: "narwhal", New: "manatee", Change: notebook.Change{Actor: "test/1"}}); err != nil {
		t.Fatal(err)
	}
	if found("narwhal") || !found("manatee") {
		t.Fatal("search after an edit sees the old body")
	}
	write(t, svc, "a", "", func(p *notebook.WriteParams) { p.Body = nil; p.Title = ptr("Platypus") })
	if !found("platypus") {
		t.Fatal("search after a title change misses the new title")
	}

	// A person edits the file directly; the next search sees it.
	path := filepath.Join(dir, "bundles", string(nb), "a.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), "manatee", "dugong", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if found("manatee") || !found("dugong") {
		t.Fatal("search after an edit outside the service sees the old body")
	}
}

var benchWords = strings.Fields("gateway billing deploy retry rollback index search storage cluster kubernetes oncall pager queue worker cache session token auth latency metrics alert database migration schema backup restore network proxy certificate secret config release pipeline build test review incident postmortem capacity quota tenant region replica shard leader follower consensus")

// BenchmarkSearch measures a search over 1000 notes of 300 words each, about
// the size of a busy agent's notebook: warm, as a running server searches
// with the notes in memory, and cold, as each shell command searches.
func BenchmarkSearch(b *testing.B) {
	st, err := store.OpenFS(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	svc := notebook.NewService(st)
	ctx := b.Context()
	if _, err := svc.CreateNotebook(ctx, nb, "", ""); err != nil {
		b.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1, 2))
	word := func() string { return benchWords[r.IntN(len(benchWords))] }
	for i := range 1000 {
		var body strings.Builder
		for range 300 {
			body.WriteString(word() + " ")
		}
		p := notebook.WriteParams{
			ID: notebook.NoteID(fmt.Sprintf("n/%04d", i)), Body: ptr(body.String()),
			Title: ptr(word() + " " + word()), Change: notebook.Change{Actor: "bench/1"},
		}
		if _, _, err := svc.WriteNote(ctx, nb, p); err != nil {
			b.Fatal(err)
		}
	}
	query := notebook.SearchParams{Query: "gateway rollback latency"}
	b.Run("warm", func(b *testing.B) {
		if _, _, err := svc.Search(ctx, nb, query); err != nil { // load and split once
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if _, _, err := svc.Search(ctx, nb, query); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, _, err := notebook.NewService(st).Search(ctx, nb, query); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// Many searches on a cold service split each note once and race on nothing;
// run with -race.
func TestConcurrentSearch(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	for i := range 20 {
		write(t, svc, fmt.Sprintf("n/%02d", i), "gateway retries the walrus queue\n")
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hits, _, err := svc.Search(ctx, nb, notebook.SearchParams{Query: "walrus queue"})
			if err != nil || len(hits) != 20 {
				t.Errorf("search: %d hits, %v; want 20", len(hits), err)
			}
		}()
	}
	wg.Wait()
}

// A word and its plural are the same word to search, including those that end
// in a single z-and-e, which are not the double-z plurals ("buzzes").
func TestSearchFindsPluralsEndingInZes(t *testing.T) {
	svc, _ := newService(t)
	write(t, svc, "a", "Check the sizes of the prizes.\n")
	for _, q := range []string{"size", "sizes", "prize", "prizes"} {
		hits, _, err := svc.Search(t.Context(), nb, notebook.SearchParams{Query: q})
		if err != nil || len(hits) != 1 {
			t.Errorf("Search(%q) = %d hits, %v; want 1", q, len(hits), err)
		}
	}
}
