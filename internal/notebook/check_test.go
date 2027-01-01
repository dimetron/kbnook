package notebook_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
)

// kinds returns the kinds a check reported, in order, for easy comparison.
func kinds(problems []notebook.Problem) []string {
	out := make([]string, len(problems))
	for i, p := range problems {
		out[i] = string(p.Kind)
	}
	return out
}

// reasons returns the reasons a check reported for one note, or for all when
// id is empty.
func reasons(problems []notebook.Problem, id string) string {
	var out []string
	for _, p := range problems {
		if id == "" || p.NoteID == id {
			out = append(out, p.Reason)
		}
	}
	return strings.Join(out, "\n")
}

// TestCheckCleanNotebook holds that a notebook the server wrote checks clean:
// a check that fires on healthy notebooks is noise nobody reads.
func TestCheckCleanNotebook(t *testing.T) {
	svc, _ := newService(t)
	write(t, svc, "services/billing", "Billing retries, see [ada](/people/ada.md).\n")
	write(t, svc, "people/ada", "Ada owns billing.\n")
	if _, err := svc.CreateADR(t.Context(), nb, notebook.ADRParams{
		Title: "Use plain files", Decision: "Store notes as files.", Status: notebook.ADRAccepted,
	}); err != nil {
		t.Fatal(err)
	}

	problems, err := svc.Check(t.Context(), nb)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(problems) != 0 {
		t.Errorf("a notebook the server wrote reported %d problems: %v", len(problems), problems)
	}
}

// TestCheckFindsEveryKind holds that each problem a check claims to report is
// reachable, one case per kind, on a real directory.
func TestCheckFindsEveryKind(t *testing.T) {
	for _, tc := range []struct {
		name string
		// seed writes the notebook and returns the expected problem kind.
		seed func(t *testing.T, svc *notebook.Service, dir string) notebook.ProblemKind
		want string // a phrase from the reason
	}{
		{
			name: "a link to a note that does not exist",
			seed: func(t *testing.T, svc *notebook.Service, dir string) notebook.ProblemKind {
				write(t, svc, "a", "See [nowhere](/does/not/exist.md).\n")
				return notebook.ProblemLink
			},
			want: "does/not/exist",
		},
		{
			name: "a status outside the OKF lifecycle",
			seed: func(t *testing.T, svc *notebook.Service, dir string) notebook.ProblemKind {
				write(t, svc, "a", "body\n", func(p *notebook.WriteParams) {
					s := notebook.Status("nonsense")
					p.Status = &s
				})
				return notebook.ProblemFrontmatter
			},
			want: "draft, stable or deprecated",
		},
		{
			name: "a stale note",
			seed: func(t *testing.T, svc *notebook.Service, dir string) notebook.ProblemKind {
				write(t, svc, "a", "body\n", func(p *notebook.WriteParams) {
					p.StaleAfter = ptr(testNow.AddDate(-1, 0, 0))
				})
				return notebook.ProblemStale
			},
			want: "has passed",
		},
		{
			name: "an index that does not match the notes",
			seed: func(t *testing.T, svc *notebook.Service, dir string) notebook.ProblemKind {
				write(t, svc, "a", "body\n")
				// The server keeps the index in step with its own writes,
				// so a mismatch comes from a hand edit.
				index := filepath.Join(dir, "bundles", string(nb), "index.md")
				if err := os.WriteFile(index, []byte("# hand-edited\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				return notebook.ProblemIndex
			},
			want: "index.md",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, dir := newService(t)
			wantKind := tc.seed(t, svc, dir)
			problems, err := svc.Check(t.Context(), nb)
			if err != nil {
				t.Fatalf("Check: %v", err)
			}
			if !hasKind(problems, wantKind) {
				t.Fatalf("check reported %v, want a %s problem", kinds(problems), wantKind)
			}
			if got := reasons(problems, ""); !strings.Contains(got, tc.want) {
				t.Errorf("reasons = %q, want it to mention %q", got, tc.want)
			}
		})
	}
}

func hasKind(problems []notebook.Problem, kind notebook.ProblemKind) bool {
	for _, p := range problems {
		if p.Kind == kind {
			return true
		}
	}
	return false
}

// TestCheckADRNumbers holds the numbering rule: decisions are 1..n with no
// repeat and no gap, since the number is how one decision refers to another.
func TestCheckADRNumbers(t *testing.T) {
	t.Run("a gap", func(t *testing.T) {
		svc, dir := newService(t)
		writeADR(t, dir, "adr/0001-one", notebook.ADRAccepted, "")
		writeADR(t, dir, "adr/0003-three", notebook.ADRAccepted, "")
		problems := check(t, svc)
		if !hasKind(problems, notebook.ProblemADRNumbers) {
			t.Fatalf("check reported %v, want an adr-numbers problem", kinds(problems))
		}
		if got := reasons(problems, ""); !strings.Contains(got, "numbered 2") {
			t.Errorf("reason = %q, want it to name the missing number", got)
		}
	})

	t.Run("a repeated number", func(t *testing.T) {
		svc, dir := newService(t)
		writeADR(t, dir, "adr/0001-one", notebook.ADRAccepted, "")
		writeADR(t, dir, "adr/0001-again", notebook.ADRAccepted, "")
		problems := check(t, svc)
		if !hasKind(problems, notebook.ProblemADRNumbers) {
			t.Fatalf("check reported %v, want an adr-numbers problem", kinds(problems))
		}
		if got := reasons(problems, ""); !strings.Contains(got, "already uses") {
			t.Errorf("reason = %q, want it to name the collision", got)
		}
	})
}

// TestCheckSupersessionIsTwoSided holds that the link is reported when only
// one side of it was written: an agent editing frontmatter by hand is the way
// that happens.
func TestCheckSupersessionIsTwoSided(t *testing.T) {
	t.Run("marked superseded with no replacement named", func(t *testing.T) {
		svc, dir := newService(t)
		writeADR(t, dir, "adr/0001-one", notebook.ADRSuperseded, "")
		problems := check(t, svc)
		if !hasKind(problems, notebook.ProblemSupersession) {
			t.Fatalf("check reported %v, want a supersession problem", kinds(problems))
		}
		if got := reasons(problems, "adr/0001-one"); !strings.Contains(got, "superseded_by") {
			t.Errorf("reason = %q, want it to name the missing key", got)
		}
	})

	t.Run("the replacing ADR does not list what it replaced", func(t *testing.T) {
		svc, dir := newService(t)
		writeADR(t, dir, "adr/0001-one", notebook.ADRSuperseded, "/adr/0002-two.md")
		writeADR(t, dir, "adr/0002-two", notebook.ADRAccepted, "")
		problems := check(t, svc)
		if !hasKind(problems, notebook.ProblemSupersession) {
			t.Fatalf("check reported %v, want a supersession problem", kinds(problems))
		}
		if got := reasons(problems, "adr/0001-one"); !strings.Contains(got, "supersedes") {
			t.Errorf("reason = %q, want it to say the newer ADR lacks the link", got)
		}
	})

	t.Run("a supersession the server recorded checks clean", func(t *testing.T) {
		svc, _ := newService(t)
		first, err := svc.CreateADR(t.Context(), nb, notebook.ADRParams{
			Title: "One", Decision: "First.", Status: notebook.ADRAccepted,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateADR(t.Context(), nb, notebook.ADRParams{
			Title: "Two", Decision: "Second.", Status: notebook.ADRAccepted,
			Supersedes: []string{string(first.ID)},
		}); err != nil {
			t.Fatal(err)
		}
		problems := check(t, svc)
		if hasKind(problems, notebook.ProblemSupersession) || hasKind(problems, notebook.ProblemADRNumbers) {
			t.Errorf("a supersession the server recorded reported %v", problems)
		}
	})
}

// TestCheckFixRegeneratesTheIndex holds what --fix repairs, and that it
// repairs nothing else: the notes are the agent's, and the check only reports
// what is wrong with them.
func TestCheckFixRegeneratesTheIndex(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "See [nowhere](/does/not/exist.md).\n")

	// A broken index, as a person editing the file might leave.
	indexFile := filepath.Join(dir, "bundles", string(nb), "index.md")
	if err := os.WriteFile(indexFile, []byte("# stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	problems := check(t, svc)
	if !hasKind(problems, notebook.ProblemIndex) {
		t.Fatalf("check reported %v, want an index problem", kinds(problems))
	}

	if err := svc.Fix(t.Context(), nb); err != nil {
		t.Fatalf("Fix: %v", err)
	}
	after := check(t, svc)
	if hasKind(after, notebook.ProblemIndex) {
		t.Errorf("the index is still reported after Fix: %v", after)
	}
	// The broken link is the note's, not the index's, so it stays.
	if !hasKind(after, notebook.ProblemLink) {
		t.Errorf("Fix repaired something it does not own: %v", kinds(after))
	}
}

// TestCheckEmptyNotebookIsClean holds that a notebook with no notes reports
// nothing: the server writes the index with the first note, so an empty
// notebook has no index to be wrong.
func TestCheckEmptyNotebookIsClean(t *testing.T) {
	svc, _ := newService(t)
	if problems := check(t, svc); len(problems) != 0 {
		t.Errorf("an empty notebook reported %d problems: %v", len(problems), problems)
	}
}

// TestCheckMissingIndexIsReported holds that a bundle that has notes but no
// index is reported, and repaired by Fix.
func TestCheckMissingIndexIsReported(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "body\n")
	if err := os.Remove(filepath.Join(dir, "bundles", string(nb), "index.md")); err != nil {
		t.Fatal(err)
	}
	if problems := check(t, svc); !hasKind(problems, notebook.ProblemIndex) {
		t.Errorf("a bundle with no index reported %v, want an index problem", kinds(problems))
	}
	if err := svc.Fix(t.Context(), nb); err != nil {
		t.Fatalf("Fix: %v", err)
	}
	if problems := check(t, svc); hasKind(problems, notebook.ProblemIndex) {
		t.Errorf("the index is still reported after Fix: %v", problems)
	}
}

// TestCheckMalformedFrontmatterIsReported holds that a document that opens
// frontmatter and never closes it is reported, since its metadata is
// silently lost: the file is read as a note whose body is the whole text.
func TestCheckMalformedFrontmatterIsReported(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "clean\n") // so the bundle directory exists
	path := filepath.Join(dir, "bundles", string(nb), "unterminated.md")
	if err := os.WriteFile(path, []byte("---\ntype: Note\ntitle: Lost\nno end\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	problems := check(t, svc)
	if !hasKind(problems, notebook.ProblemFrontmatter) {
		t.Fatalf("check reported %v, want a frontmatter problem", kinds(problems))
	}
	if got := reasons(problems, "unterminated"); !strings.Contains(got, "never closes") {
		t.Errorf("reason = %q, want it to say the block is unterminated", got)
	}
}

// TestCheckReadsTheStoreNotTheCache holds that a check sees what is on disk,
// including a note changed behind the server's back, which is the case a
// check exists for.
func TestCheckReadsTheStoreNotTheCache(t *testing.T) {
	svc, dir := newService(t)
	write(t, svc, "a", "clean body\n")
	if problems := check(t, svc); len(problems) != 0 {
		t.Fatalf("the notebook is not clean to begin with: %v", problems)
	}

	// A person breaks the link by hand, after the server has loaded the note.
	path := filepath.Join(dir, "bundles", string(nb), "a.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(data), "clean body", "See [gone](/gone.md).", 1)
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}

	if problems := check(t, svc); !hasKind(problems, notebook.ProblemLink) {
		t.Errorf("a hand edit behind the server reported %v, want a link problem", kinds(problems))
	}
}

// check runs Check and fails the test if it errors.
func check(t *testing.T, svc *notebook.Service) []notebook.Problem {
	t.Helper()
	problems, err := svc.Check(t.Context(), nb)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return problems
}

// writeADR writes an ADR file directly, the way a person hand-editing the
// bundle would. That is how a check's own cases are set up with a malformed
// number or a one-sided supersession, which no tool would write.
func writeADR(t *testing.T, dataDir, id string, status notebook.ADRStatus, supersededBy string) {
	t.Helper()
	dir := filepath.Join(dataDir, "bundles", string(nb))
	extra := ""
	if supersededBy != "" {
		extra = "superseded_by: \"" + supersededBy + "\"\n"
	}
	doc := "---\ntype: ADR\ntitle: " + titleOf(id) + "\nadr_status: " + string(status) + "\nstatus: deprecated\n" + extra +
		"---\n\n# Decision\n\nSomething.\n"
	target := filepath.Join(dir, filepath.FromSlash(id+".md"))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(doc), 0o644); err != nil {
		t.Fatalf("write ADR %s: %v", id, err)
	}
}

func titleOf(id string) string {
	if i := strings.LastIndexByte(id, '-'); i >= 0 {
		return id[i+1:]
	}
	return id
}

// TestCheckOverview holds an overview to what its type promises, and holds
// that one of another type promises nothing.
func TestCheckOverview(t *testing.T) {
	typed := func(typ string) func(*notebook.WriteParams) {
		return func(p *notebook.WriteParams) { p.Type = &typ }
	}
	const complete = "Kinds: `Concept`, `Person`, in `terms/` and `people/`. Start at [refund](/terms/refund.md).\n"
	for _, tc := range []struct {
		name     string
		typ      string
		overview string
		more     func(t *testing.T, svc *notebook.Service)
		want     []string // a phrase of each reason, in order
	}{
		{name: "complete", typ: notebook.OverviewType, overview: complete},
		{
			name: "a type and a directory it leaves out", typ: notebook.OverviewType,
			overview: "A `Concept` is in `terms/`, such as [refund](/terms/refund.md). Person and people/ are not in backquotes.\n",
			want:     []string{"type `Person`", "directory `people/`"},
		},
		{
			name: "notes that only link to each other", typ: notebook.OverviewType, overview: complete,
			more: func(t *testing.T, svc *notebook.Service) {
				write(t, svc, "terms/x", "See [y](/terms/y.md).\n", typed("Concept"))
				write(t, svc, "terms/y", "See [x](/terms/x.md).\n", typed("Concept"))
			},
			want: []string{"cannot be reached", "cannot be reached"},
		},
		{
			// A reader cannot follow backlinks through a note that is not there.
			name: "a missing note connects nothing", typ: notebook.OverviewType,
			overview: complete + "See [gone](/terms/gone.md).\n",
			more: func(t *testing.T, svc *notebook.Service) {
				write(t, svc, "terms/x", "See [gone](/terms/gone.md).\n", typed("Concept"))
			},
			want: []string{"cannot be reached"},
		},
		{name: "another type promises nothing", typ: "Note", overview: "Hello.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newService(t)
			write(t, svc, "overview", tc.overview, typed(tc.typ))
			write(t, svc, "terms/refund", "Money back.\n", typed("Concept"))
			// Reached through a backlink only: nothing links to ada.
			write(t, svc, "people/ada", "Ada approves every [refund](/terms/refund.md).\n", typed("Person"))
			if tc.more != nil {
				tc.more(t, svc)
			}
			problems := slices.DeleteFunc(check(t, svc), func(p notebook.Problem) bool {
				return p.Kind == notebook.ProblemLink // broken links have their own test
			})
			if len(problems) != len(tc.want) {
				t.Fatalf("got %v, want %d problems", problems, len(tc.want))
			}
			for i, p := range problems {
				if p.Kind != notebook.ProblemOverview || !strings.Contains(p.Reason, tc.want[i]) {
					t.Errorf("problem %d = %v, want an overview problem that mentions %q", i, p, tc.want[i])
				}
			}
		})
	}
}
