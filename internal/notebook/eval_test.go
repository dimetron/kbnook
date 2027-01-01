package notebook_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
)

// The evaluations below are the evidence for ADR 11 and ADR 13. They search real
// notebooks with queries written by authors who saw neither the ranking code
// nor any result; testdata/eval/README.md says how. `task eval` prints the
// numbers.

// evalQuery is one question asked of a notebook.
type evalQuery struct {
	// Kind is "same" when the query uses the note's own words, "other" when
	// it names the subject differently, "question" when it is a whole
	// sentence, and "none" or "question-none" when no note answers it.
	Kind  string `json:"kind"`
	Retry string `json:"retry"` // what the searcher would try next
	notebook.Question
}

// evalCorpora are the notebooks with queries under testdata/eval, and where
// their bundles are. One that is not checked out is skipped.
var evalCorpora = []struct{ name, bundle string }{
	{"docs", "../../docs"},
	{"ai-engineering", "../../tmp/kbnook-examples/examples/ai-engineering/bundles/ai-engineering"},
	{"thoughtworks-radar", "../../tmp/kbnook-examples/examples/thoughtworks-radar/bundles/thoughtworks-radar"},
	{"ontology-pipeline", "../../tmp/kbnook-examples/examples/ontology-pipeline/bundles/ontology-pipeline"},
	{"okf-agent-memory", "../../tmp/okf-agent-memory/knowledge"},
}

// evalTally counts what searching for some queries found.
type evalTally struct {
	queries, first, answered, answeredWeak, missedWeak int
	none, noneWeak                                     int
	secondTries, answeredByNow                         int // with one more search when the first is weak and missed
	mrr                                                float64
}

func (e *evalTally) add(o evalTally) {
	e.queries += o.queries
	e.first += o.first
	e.answered += o.answered
	e.answeredWeak += o.answeredWeak
	e.missedWeak += o.missedWeak
	e.none += o.none
	e.noneWeak += o.noneWeak
	e.secondTries += o.secondTries
	e.answeredByNow += o.answeredByNow
	e.mrr += o.mrr
}

func (e evalTally) log(t *testing.T, label string) {
	t.Helper()
	t.Logf("%s: answered %d of %d, %d in first place, MRR %.2f; after a second try on %d missed ones %d; weak: %d/%d without an answer, %d/%d missed, %d/%d answered",
		label, e.answered, e.queries, e.first, e.mrr/float64(max(e.queries, 1)), e.secondTries, e.answeredByNow,
		e.noneWeak, e.none, e.missedWeak, e.queries-e.answered, e.answeredWeak, e.answered)
}

// tally evaluates the queries of the given kinds.
func tally(t *testing.T, svc *notebook.Service, queries []evalQuery, kinds ...string) evalTally {
	t.Helper()
	var e evalTally
	for _, q := range queries {
		if !slices.Contains(kinds, q.Kind) {
			continue
		}
		a := ask(t, svc, q.Question)
		if len(q.Want) == 0 {
			e.none++
			e.noneWeak += count(a.Weak)
			continue
		}
		e.queries++
		switch {
		case a.OK():
			e.answered++
			e.answeredWeak += count(a.Weak)
			e.first += count(a.Place == 1)
			e.mrr += 1 / float64(a.Place)
		case a.Weak:
			e.missedWeak++
			if q.Retry != "" {
				e.secondTries++
				a = ask(t, svc, notebook.Question{Query: q.Retry, Want: q.Want})
			}
		}
		e.answeredByNow += count(a.OK())
	}
	return e
}

// ask evaluates one question.
func ask(t *testing.T, svc *notebook.Service, q notebook.Question) notebook.Answer {
	t.Helper()
	answers, err := svc.Eval(t.Context(), nb, []notebook.Question{q})
	if err != nil {
		t.Fatalf("Eval(%q): %v", q.Query, err)
	}
	return answers[0]
}

// TestEvalShortQueries holds search to queries of a few words: a second try
// on a weak result finds nearly every answer, and Weak tells a search that
// found one from a search for something the notebook does not have (ADR 11).
func TestEvalShortQueries(t *testing.T) {
	var all evalTally
	for _, c := range evalCorpora {
		t.Run(c.name, func(t *testing.T) {
			queries := evalQueries(t, c.name, c.bundle, "queries*.json") // skips a notebook that is not there
			e := tally(t, evalService(t, c.bundle, nil), queries, "same", "other", "none")
			e.log(t, c.name)
			all.add(e)
			if same := tally(t, evalService(t, c.bundle, nil), queries, "same"); same.answered < same.queries {
				t.Errorf("%d of %d queries in a note's own words find it, want all", same.answered, same.queries)
			}
		})
	}
	all.log(t, "all")
	if 10*all.noneWeak < 9*all.none {
		t.Errorf("%d of %d queries without an answer are weak, want at least 90%%", all.noneWeak, all.none)
	}
	// ADR 11 set 25% for the notebooks it tested. Those that are always here
	// are the hardest of the five, so the guard leaves some room.
	if 10*all.answeredWeak > 3*all.answered {
		t.Errorf("%d of %d answered queries are weak, want at most 30%%", all.answeredWeak, all.answered)
	}
	if want := wantAnswered(); 100*all.answered < want*all.queries {
		t.Errorf("%d of %d queries are answered, want at least %d%%", all.answered, all.queries, want)
	}
}

// TestEvalSentences holds search to questions asked as whole sentences, whose
// function words must not hide the note that answers them (ADR 13).
func TestEvalSentences(t *testing.T) {
	var all evalTally
	for _, c := range evalCorpora {
		t.Run(c.name, func(t *testing.T) {
			queries := evalQueries(t, c.name, c.bundle, "sentences.json") // skips a notebook that is not there
			e := tally(t, evalService(t, c.bundle, nil), queries, "question", "question-none")
			e.log(t, c.name)
			all.add(e)
		})
	}
	all.log(t, "all")
	if 10*all.noneWeak < 9*all.none {
		t.Errorf("%d of %d sentences without an answer are weak, want at least 90%%", all.noneWeak, all.none)
	}
	if want := wantAnswered(); 100*all.answered < want*all.queries {
		t.Errorf("%d of %d sentences are answered, want at least %d%%", all.answered, all.queries, want)
	}
}

// TestEvalOtherNames measures what recording other names for a note's subject
// does for search. The names go into the description, where a note can carry
// them today; the separate field that ADR 11 rejects scored the same.
func TestEvalOtherNames(t *testing.T) {
	for _, c := range evalCorpora[:3] { // the ones with names
		t.Run(c.name, func(t *testing.T) {
			queries := evalQueries(t, c.name, c.bundle, "queries*.json")
			names := readJSON[map[notebook.NoteID][]string](t, filepath.Join("testdata", "eval", c.name, "aliases.json"))
			without, with := evalService(t, c.bundle, nil), evalService(t, c.bundle, names)
			for _, kind := range []string{"same", "other"} {
				tally(t, without, queries, kind).log(t, kind+", as they are")
				e := tally(t, with, queries, kind)
				e.log(t, fmt.Sprintf("%s, %d notes with other names", kind, len(names)))
				if kind == "same" && e.answered < e.queries {
					t.Errorf("%d of %d queries in a note's own words find it, want all", e.answered, e.queries)
				}
			}
		})
	}
}

// wantAnswered is the least share of questions, in percent, that search must
// answer. ADR 11 and ADR 13 set 85 over several notebooks. docs is the hardest
// of them, so it is held to less when it is the only one there.
func wantAnswered() int {
	for _, c := range evalCorpora[1:] {
		if _, err := os.Stat(c.bundle); err == nil {
			return 85
		}
	}
	return 80
}

// evalQueries reads the queries for a notebook, skipping the test when the
// notebook is not there.
func evalQueries(t *testing.T, name, bundle, pattern string) []evalQuery {
	t.Helper()
	if _, err := os.Stat(bundle); errors.Is(err, fs.ErrNotExist) {
		t.Skipf("no notebook at %s", bundle)
	}
	files, err := filepath.Glob(filepath.Join("testdata", "eval", name, pattern))
	if err != nil || len(files) == 0 {
		t.Fatalf("no %s for %s (%v)", pattern, name, err)
	}
	var queries []evalQuery
	for _, f := range files {
		queries = append(queries, readJSON[[]evalQuery](t, f)...)
	}
	for i, q := range queries {
		if q.Want == nil && q.Kind == "none" { // some authors left it out
			queries[i].Want = []notebook.NoteID{}
		}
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
