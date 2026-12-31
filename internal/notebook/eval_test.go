package notebook_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
)

// The evaluations below are the evidence for ADR 11. They search real
// notebooks with queries written by authors who saw neither the ranking code
// nor any result; testdata/eval/README.md says how. `task eval` prints the
// numbers.

// evalQuery is one question asked of a notebook, with the notes that answer it.
type evalQuery struct {
	// Kind is "same" when the query uses the note's own words, "other" when
	// it names the subject differently, and "none" when no note answers it.
	Kind  string            `json:"kind"`
	Query string            `json:"query"`
	Retry string            `json:"retry"` // what the searcher would try next
	Want  []notebook.NoteID `json:"want"`
}

// evalCorpora are the notebooks with queries under testdata/eval, and where
// their bundles are. One that is not checked out is skipped.
var evalCorpora = []struct{ name, bundle string }{
	{"docs", "../../docs"},
	{"ai-engineering", "../../examples/ai-engineering/bundles/ai-engineering"},
	{"thoughtworks-radar", "../../examples/thoughtworks-radar/bundles/thoughtworks-radar"},
	{"ontology-pipeline", "../../examples/ontology-pipeline/bundles/ontology-pipeline"},
	{"okf-agent-memory", "../../tmp/okf-agent-memory/knowledge"},
}

// evalTop is how far down the hits a searcher is taken to look.
const evalTop = 5

// TestEvalWeak measures whether Weak tells the searches that found an answer
// from those that did not, and what a second try on a weak result gains. The
// limits are the ones set before the confirming run.
func TestEvalWeak(t *testing.T) {
	var none, noneWeak, answered, answeredWeak, missed, missedWeak int
	for _, c := range evalCorpora {
		t.Run(c.name, func(t *testing.T) {
			queries := evalQueries(t, c.name, c.bundle)
			svc := evalService(t, c.bundle, nil)
			var n, nw, a, aw, m, mw, retried, recovered int
			for _, q := range queries {
				hits := search(t, svc, q.Query)
				weak := notebook.Weak(hits)
				switch at := place(hits, q.Want); {
				case q.Kind == "none":
					n++
					nw += count(weak)
				case at > 0 && at <= evalTop:
					a++
					aw += count(weak)
				default:
					m++
					mw += count(weak)
					if weak && q.Retry != "" {
						at = place(search(t, svc, q.Retry), q.Want)
						recovered += count(at > 0 && at <= evalTop)
					}
				}
				retried += count(weak && q.Kind != "none")
			}
			t.Logf("weak: %d/%d without an answer, %d/%d missed, %d/%d answered; second try on weak: %d searches, answered %d -> %d of %d",
				nw, n, mw, m, aw, a, retried, a, a+recovered, a+m)
			none, noneWeak, answered, answeredWeak, missed, missedWeak = none+n, noneWeak+nw, answered+a, answeredWeak+aw, missed+m, missedWeak+mw
		})
	}
	t.Logf("all: weak: %d/%d without an answer, %d/%d missed, %d/%d answered", noneWeak, none, missedWeak, missed, answeredWeak, answered)
	if 10*noneWeak < 9*none {
		t.Errorf("%d of %d queries without an answer are weak, want at least 90%%", noneWeak, none)
	}
	if 4*answeredWeak > answered {
		t.Errorf("%d of %d answered queries are weak, want at most 25%%", answeredWeak, answered)
	}
}

// TestEvalOtherNames measures what recording other names for a note's subject
// does for search. The names go into the description, where a note can carry
// them today; the separate field that ADR 11 rejects scored the same.
func TestEvalOtherNames(t *testing.T) {
	for _, c := range evalCorpora[:3] { // the ones with names
		t.Run(c.name, func(t *testing.T) {
			queries := evalQueries(t, c.name, c.bundle)
			names := readJSON[map[notebook.NoteID][]string](t, filepath.Join("testdata", "eval", c.name, "aliases.json"))
			without, with := evalService(t, c.bundle, nil), evalService(t, c.bundle, names)
			t.Logf("%d notes with other names", len(names))
			for _, kind := range []string{"same", "other"} {
				for label, svc := range map[string]*notebook.Service{"without": without, "with": with} {
					var n, first, top, retry int
					var mrr float64
					for _, q := range queries {
						if q.Kind != kind {
							continue
						}
						n++
						at := place(search(t, svc, q.Query), q.Want)
						if at > 0 {
							mrr += 1 / float64(at)
						}
						first += count(at == 1)
						found := at > 0 && at <= evalTop
						top += count(found)
						if !found && q.Retry != "" {
							at = place(search(t, svc, q.Retry), q.Want)
							found = at > 0 && at <= evalTop
						}
						retry += count(found)
					}
					t.Logf("%-5s %-7s names: %d queries, first %d, top %d: %d, with a second try %d, MRR %.2f", kind, label, n, first, evalTop, top, retry, mrr/float64(n))
					if kind == "same" && top < n {
						t.Errorf("%d of %d queries in a note's own words find it in the first %d (%s names)", top, n, evalTop, label)
					}
				}
			}
		})
	}
}

// evalQueries reads the queries for a notebook, skipping the test when the
// notebook is not there.
func evalQueries(t *testing.T, name, bundle string) []evalQuery {
	t.Helper()
	if _, err := os.Stat(bundle); errors.Is(err, fs.ErrNotExist) {
		t.Skipf("no notebook at %s", bundle)
	}
	files, err := filepath.Glob(filepath.Join("testdata", "eval", name, "queries*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no queries for %s (%v)", name, err)
	}
	var queries []evalQuery
	for _, f := range files {
		queries = append(queries, readJSON[[]evalQuery](t, f)...)
	}
	return queries
}

// evalService returns a service whose notebook nb is a copy of bundle, with
// names added to the descriptions of its notes.
func evalService(t *testing.T, bundle string, names map[notebook.NoteID][]string) *notebook.Service {
	t.Helper()
	svc, dir := newService(t)
	if err := os.CopyFS(filepath.Join(dir, "bundles", string(nb)), os.DirFS(bundle)); err != nil {
		t.Fatal(err)
	}
	for id, also := range names {
		n, err := svc.Note(t.Context(), nb, id)
		if err != nil {
			t.Fatal(err)
		}
		desc := n.Description + " Also called " + strings.Join(also, ", ") + "."
		if _, _, err := svc.WriteNote(t.Context(), nb, notebook.WriteParams{ID: id, Description: &desc, Change: notebook.Change{Actor: "eval/1"}}); err != nil {
			t.Fatal(err)
		}
	}
	return svc
}

func search(t *testing.T, svc *notebook.Service, query string) []notebook.Hit {
	t.Helper()
	hits, _, err := svc.Search(t.Context(), nb, notebook.SearchParams{Query: query, Page: notebook.Page{Limit: 10}})
	if err != nil {
		t.Fatalf("Search(%q): %v", query, err)
	}
	return hits
}

// place is where the first wanted note is among hits, from 1, or 0.
func place(hits []notebook.Hit, want []notebook.NoteID) int {
	return 1 + slices.IndexFunc(hits, func(h notebook.Hit) bool { return slices.Contains(want, h.Note.ID) })
}

func count(b bool) int {
	if b {
		return 1
	}
	return 0
}

func readJSON[T any](t *testing.T, path string) T {
	t.Helper()
	var v T
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}
