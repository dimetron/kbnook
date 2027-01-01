package notebook_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// TestNotebooksDescribeThemselves holds docs, and the example notebooks when
// their private repository is checked out under tmp/, to
// what the skills teach: an overview that explains the kinds of note and
// reaches every one of them, no other problem, and a right answer to at
// least nine in ten of the notebook's questions (ADR 14).
func TestNotebooksDescribeThemselves(t *testing.T) {
	bundles, err := filepath.Glob("../../tmp/kbnook-examples/examples/*/bundles/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, bundle := range append(bundles, "../../docs") {
		id := notebook.NotebookID(filepath.Base(bundle))
		t.Run(string(id), func(t *testing.T) {
			svc := openCopy(t, id, bundle)
			n, err := svc.Note(t.Context(), id, "overview")
			if err != nil {
				t.Fatal(err)
			}
			if n.Type != notebook.OverviewType {
				t.Errorf("the overview has type %q, want %q", n.Type, notebook.OverviewType)
			}
			problems, err := svc.Check(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range problems {
				if p.Kind != notebook.ProblemStale { // a matter of the day, not of the commit
					t.Errorf("%s: %s: %s", p.Kind, p.NoteID, p.Reason)
				}
			}

			data, ok := dataDir(bundle)
			file := filepath.Join(data, "questions.json")
			if !ok || id == "ai-engineering" || id == "thoughtworks-radar" {
				return // TestEval asks docs and these two
			}
			questions := readJSON[[]notebook.Question](t, file)
			if len(questions) == 0 {
				t.Fatalf("%s has no questions", file)
			}
			answers, err := svc.Eval(t.Context(), id, questions)
			if err != nil {
				t.Fatal(err)
			}
			passed := 0
			for _, a := range answers {
				if a.OK() {
					passed++
				} else {
					t.Logf("not answered: %q", a.Query)
				}
			}
			if 10*passed < 9*len(answers) {
				t.Errorf("%d of %d questions pass, want at least 90%%", passed, len(answers))
			}
		})
	}
}

// TestOpenCopyKeepsTheTitle: an index that does not match the title in the
// notebook's own metadata is found in the copy too.
func TestOpenCopyKeepsTheTitle(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "First.\n")
	meta := filepath.Join(dir, "notebooks", string(nb)+".json")
	m := readJSON[map[string]any](t, meta)
	m["title"] = "Renamed"
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(meta, data, 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err := openCopy(t, nb, filepath.Join(dir, "bundles", string(nb))).Check(t.Context(), nb)
	if err != nil {
		t.Fatal(err)
	}
	if !hasKind(problems, notebook.ProblemIndex) {
		t.Errorf("problems = %v, want the index that has the old title", problems)
	}
}

// TestOpenCopyOfABundleOnItsOwn: what lies two directories above a bundle
// that is not in a data directory, as docs is not, has nothing to do with it.
func TestOpenCopyOfABundleOnItsOwn(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "First.\n")
	bundle := filepath.Join(dir, "repo", "docs")
	if err := os.CopyFS(bundle, os.DirFS(filepath.Join(dir, "bundles", string(nb)))); err != nil {
		t.Fatal(err)
	}
	stray := `{"id":"` + string(nb) + `","title":"Someone else's"}`
	if err := os.WriteFile(filepath.Join(dir, "notebooks", string(nb)+".json"), []byte(stray), 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err := openCopy(t, nb, bundle).Check(t.Context(), nb)
	if err != nil || len(problems) != 0 {
		t.Errorf("problems = %v, %v; want none", problems, err)
	}
}

// dataDir returns the data directory that bundle is in, if it is in one.
func dataDir(bundle string) (string, bool) {
	bundles := filepath.Dir(bundle)
	return filepath.Dir(bundles), filepath.Base(bundles) == "bundles"
}

// openCopy returns a service with a copy of bundle as the notebook id, and of
// its metadata. A bundle on its own, such as docs, has none: its title is then
// the one its index has, so that the index can match.
func openCopy(t *testing.T, id notebook.NotebookID, bundle string) *notebook.Service {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "bundles", string(id)), os.DirFS(bundle)); err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc := notebook.NewService(st)
	file := filepath.Join("notebooks", string(id)+".json")
	if data, ok := dataDir(bundle); ok {
		meta, err := os.ReadFile(filepath.Join(data, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "notebooks"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), meta, 0o644); err != nil {
			t.Fatal(err)
		}
		return svc
	}
	index, err := os.ReadFile(filepath.Join(bundle, "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile(`(?m)^# (.+)$`).FindSubmatch(index)
	if heading == nil {
		t.Fatalf("%s: index.md has no heading", bundle)
	}
	if _, err := svc.CreateNotebook(t.Context(), id, string(heading[1]), ""); err != nil {
		t.Fatal(err)
	}
	return svc
}
