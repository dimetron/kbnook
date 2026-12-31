package notebook_test

import (
	"context"
	"slices"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// countingStore counts the listings of a store.
type countingStore struct {
	notebook.Store
	lists int
}

func (s *countingStore) List(ctx context.Context, prefix string) ([]notebook.Object, error) {
	s.lists++
	return s.Store.List(ctx, prefix)
}

func TestEvalReadsTheNotebookOnce(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &countingStore{Store: fs}
	svc := notebook.NewService(st)
	if _, err := svc.CreateNotebook(t.Context(), nb, "Agent A", ""); err != nil {
		t.Fatal(err)
	}
	write(t, svc, "billing", "Billing retries a failed charge.\n")
	write(t, svc, "tea", "Ada likes tea, and tea likes Ada.\n")

	var questions []notebook.Question
	for _, q := range []string{"failed charge", "tea", "who likes tea", "zebra"} {
		questions = append(questions, notebook.Question{Query: q, Want: []notebook.NoteID{}})
	}
	st.lists = 0
	if _, err := svc.Eval(t.Context(), nb, questions[:1]); err != nil {
		t.Fatal(err)
	}
	one := st.lists
	st.lists = 0
	answers, err := svc.Eval(t.Context(), nb, questions)
	if err != nil {
		t.Fatal(err)
	}
	if st.lists != one {
		t.Errorf("Eval of %d questions listed the store %d times, of one question %d; want the same", len(questions), st.lists, one)
	}

	// The answers are those Search gives.
	for _, a := range answers {
		hits, _, err := svc.Search(t.Context(), nb, notebook.SearchParams{Query: a.Query, Page: notebook.Page{Limit: notebook.EvalTop}})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(a.Found, hitIDs(hits)) || a.Weak != notebook.Weak(hits) {
			t.Errorf("Eval(%q) found %v, weak %v; Search finds %v, weak %v", a.Query, a.Found, a.Weak, hitIDs(hits), notebook.Weak(hits))
		}
	}
}
