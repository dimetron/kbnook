package notebook

import (
	"context"
	"slices"
)

// EvalTop is how many hits a searcher is taken to look at: a question is
// answered when a note it wants is among them.
const EvalTop = 5

// Question is something a notebook is expected to answer when it is searched
// for, or, when it wants no note, something it is expected not to know.
type Question struct {
	Query string `json:"query"`
	// Want is the notes that answer it, any one of which will do. It is empty
	// but not nil for a question the notebook should not be able to answer.
	Want []NoteID `json:"want"`
}

// Answer is what searching for a question found.
type Answer struct {
	Question
	// Place is where the first wanted note is among the first EvalTop hits,
	// from 1; 0 when it is not there.
	Place int
	Weak  bool     // Weak of the hits
	Found []NoteID // the first EvalTop hits
}

// OK reports whether the search did what the question expects: it found a
// wanted note or, when none is wanted, its result was weak.
func (a Answer) OK() bool {
	if len(a.Want) == 0 {
		return a.Weak
	}
	return a.Place > 0
}

// Eval searches a notebook for every question and returns the answers in the
// same order. A question that wants a note the notebook does not have is a
// mistake in the questions, and is reported as one. The notes are read once,
// so every answer is about the same notebook.
func (s *Service) Eval(ctx context.Context, nb NotebookID, questions []Question) ([]Answer, error) {
	notes, err := s.load(ctx, nb)
	if err != nil {
		return nil, err
	}
	known := make(map[NoteID]bool, len(notes))
	for _, n := range notes {
		known[n.ID] = true
	}
	for i, q := range questions {
		if len(queryTerms(q.Query)) == 0 {
			return nil, invalid("questions", "number %d has no words to search for", i+1)
		}
		if q.Want == nil {
			return nil, invalid("questions", "%q does not say which notes it wants; an empty list means that none answers it", q.Query)
		}
		for _, id := range q.Want {
			if !known[id] {
				return nil, invalid("questions", "%q wants note %q, which is not in the notebook", q.Query, id)
			}
		}
	}

	answers := make([]Answer, len(questions))
	for i, q := range questions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		terms := contentTerms(queryTerms(q.Query))
		hits := bestFirst(find(nb, notes, terms, SearchParams{Query: q.Query}), terms)
		hits = hits[:min(len(hits), EvalTop)]
		a := Answer{Question: q, Weak: Weak(hits), Found: make([]NoteID, len(hits))}
		for j, h := range hits {
			a.Found[j] = h.Note.ID
			if a.Place == 0 && slices.Contains(q.Want, h.Note.ID) {
				a.Place = j + 1
			}
		}
		answers[i] = a
	}
	return answers, nil
}
