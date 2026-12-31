package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dimetron/kbnook/internal/notebook"
)

// evalView is the --json shape of notebook eval.
type evalView struct {
	Notebook string       `json:"notebook"`
	Answers  []answerView `json:"answers"`
	Passed   int          `json:"passed"`
	Total    int          `json:"total"`
}

type answerView struct {
	notebook.Question
	OK    bool              `json:"ok"`
	Place int               `json:"place,omitempty"`
	Weak  bool              `json:"weak,omitempty"`
	Found []notebook.NoteID `json:"found"`
}

func (a *app) notebookEval(ctx context.Context, args []string) error {
	f := a.flags("notebook eval", "<file>", fmt.Sprintf(`Search the notebook for every question in a JSON file ("-" is standard
input) and report the ones that fail. The file is a list of
  {"query": "refund owner", "want": ["services/billing"]}
A question passes when one of the notes it wants is among the first %d hits.
With "want": [] it passes when the result is weak: the notebook should not
pretend to know. Exits nonzero when fewer than --min percent pass, so it can
gate CI.`, notebook.EvalTop), true)
	minimum := f.Int("min", 100, "percentage of the questions that must pass")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	if *minimum < 0 || *minimum > 100 {
		return fmt.Errorf("--min is %d; want a percentage from 0 to 100", *minimum)
	}
	questions, err := a.questions(pos[0])
	if err != nil {
		return err
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	answers, err := svc.Eval(ctx, nb, questions)
	if err != nil {
		return err
	}
	out := evalView{Notebook: string(nb), Answers: make([]answerView, len(answers)), Total: len(answers)}
	for i, ans := range answers {
		out.Answers[i] = answerView{ans.Question, ans.OK(), ans.Place, ans.Weak, ans.Found}
		if ans.OK() {
			out.Passed++
		}
	}
	err = a.emit(f.json, out, func(w io.Writer) {
		for _, ans := range out.Answers {
			if ans.OK {
				continue
			}
			want := "no note"
			if len(ans.Want) > 0 {
				want = joinIDs(ans.Want)
			}
			found := "nothing"
			if len(ans.Found) > 0 {
				found = joinIDs(ans.Found)
			}
			fmt.Fprintf(w, "FAIL  %s\n      want  %s\n      found %s\n", ans.Query, want, found)
		}
		fmt.Fprintf(w, "%s: %d of %d questions pass\n", nb, out.Passed, out.Total)
	})
	if err != nil {
		return err
	}
	if 100*out.Passed < *minimum*out.Total {
		return ErrFoundProblems
	}
	return nil
}

// questions reads the question file of notebook eval.
func (a *app) questions(file string) ([]notebook.Question, error) {
	in := a.Stdin
	if file != "-" {
		fh, err := os.Open(file)
		if err != nil {
			return nil, fmt.Errorf("reading the questions: %w", err)
		}
		defer fh.Close()
		in = fh
	}
	var questions []notebook.Question
	dec := json.NewDecoder(in)
	if err := dec.Decode(&questions); err != nil {
		return nil, fmt.Errorf("reading the questions in %s: %w; want a JSON list of {\"query\", \"want\"}", file, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s has more after the list of questions; want one JSON list", file)
	}
	if len(questions) == 0 {
		return nil, fmt.Errorf("%s has no questions", file)
	}
	return questions, nil
}

func joinIDs(ids []notebook.NoteID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = string(id)
	}
	return strings.Join(s, ", ")
}
