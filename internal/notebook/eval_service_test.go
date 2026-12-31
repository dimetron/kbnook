package notebook_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// countingStore counts the listings of a store, and calls onList after each.
type countingStore struct {
	notebook.Store
	lists  int
	onList func()
}

func (s *countingStore) List(ctx context.Context, prefix string) ([]notebook.Object, error) {
	s.lists++
	objects, err := s.Store.List(ctx, prefix)
	if s.onList != nil {
		s.onList()
	}
	return objects, err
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

func TestEvalStopsWhenCanceled(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &countingStore{Store: fs}
	svc := notebook.NewService(st)
	if _, err := svc.CreateNotebook(t.Context(), nb, "Agent A", ""); err != nil {
		t.Fatal(err)
	}
	write(t, svc, "tea", "Ada likes tea.\n")
	questions := []notebook.Question{{Query: "tea", Want: []notebook.NoteID{"tea"}}}
	if _, err := svc.Eval(t.Context(), nb, questions); err != nil { // fills the note cache
		t.Fatal(err)
	}

	// Canceled once the notes are listed: nothing is left to read, so only
	// Eval itself can notice.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st.onList = cancel
	if answers, err := svc.Eval(ctx, nb, questions); !errors.Is(err, context.Canceled) {
		t.Errorf("Eval canceled after reading the notebook = %v, %v; want context.Canceled", answers, err)
	}
}
