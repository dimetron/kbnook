package notebook

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ProblemKind says what a check found wrong with a notebook. A kind is a
// value the caller can branch on, not prose.
type ProblemKind string

// The problems a check can report.
const (
	// ProblemFrontmatter is frontmatter that does not parse: a block that is
	// opened and never closed, or a value that is not the shape its key
	// implies, such as a date that is not a date or a status outside the
	// lifecycle OKF defines.
	ProblemFrontmatter ProblemKind = "frontmatter"
	// ProblemLink is a link to a note that does not exist.
	ProblemLink ProblemKind = "link"
	// ProblemADRNumbers is ADR numbers that repeat or leave a gap: the
	// numbers must be 1..n with no repeats, since the number is how one
	// decision refers to another.
	ProblemADRNumbers ProblemKind = "adr-numbers"
	// ProblemSupersession is supersession that points one way only: a
	// decision marked superseded with no record of what replaced it, or a
	// supersession link to a decision that does not carry the link back.
	ProblemSupersession ProblemKind = "supersession"
	// ProblemStale is a note whose stale_after has passed and that should be
	// re-checked.
	ProblemStale ProblemKind = "stale"
	// ProblemIndex is an index.md that does not match the notes in the
	// bundle, which `--fix` repairs by regenerating it.
	ProblemIndex ProblemKind = "index"
	// ProblemOverview is a notebook whose overview, by having the type
	// OverviewType, says that it describes the notebook and does not: it
	// leaves out a kind of note or a directory, or a note cannot be reached
	// from it.
	ProblemOverview ProblemKind = "overview"
)

// Problem is one thing a check found. It names the note it is about, when
// there is one, and says what is wrong in the words a person reads.
type Problem struct {
	Kind   ProblemKind `json:"kind"`
	NoteID string      `json:"note_id,omitempty"`
	Reason string      `json:"reason"`
}

// Check reports every problem a notebook has, in bundle order. It reads the
// notes as they are stored, so a bundle a person edited by hand is checked as
// it now is rather than as the server last saw it.
func (s *Service) Check(ctx context.Context, nb NotebookID) ([]Problem, error) {
	if _, err := s.Notebook(ctx, nb); err != nil {
		return nil, err
	}
	notes, err := s.load(ctx, nb)
	if err != nil {
		return nil, err
	}
	// Problems are collected per note first, so the result reads in bundle
	// order and a note's own problems stay together. A problem about no one
	// note, such as a gap in the ADR numbers, goes under the empty ID and is
	// reported before any note's.
	byNote := make(map[NoteID][]Problem, len(notes))
	add := func(id NoteID, kind ProblemKind, format string, args ...any) {
		byNote[id] = append(byNote[id], Problem{Kind: kind, NoteID: string(id), Reason: fmt.Sprintf(format, args...)})
	}

	// The notes are loaded, so every note has parsed; what can still be
	// wrong with its frontmatter is a value this package interprets.
	for _, n := range notes {
		s.checkFrontmatter(n, add)
		s.checkStale(n, add)
	}
	s.checkLinks(notes, add)
	s.checkADRs(notes, add)
	checkOverview(notes, add)

	var out []Problem
	out = append(out, byNote[""]...)
	for _, n := range notes {
		out = append(out, byNote[n.ID]...)
	}
	if idx, err := s.checkIndex(ctx, nb, notes); err != nil {
		return nil, err
	} else if idx != nil {
		out = append(out, *idx)
	}
	return out, nil
}

// Fix repairs the problems a check reports that the server can repair on its
// own: it regenerates index.md from the notes. Everything else a check
// reports is about the notes themselves, which the server does not rewrite,
// so it is left for a person or the agent that owns the notebook.
func (s *Service) Fix(ctx context.Context, nb NotebookID) error {
	if _, err := s.Notebook(ctx, nb); err != nil {
		return err
	}
	return s.writeIndex(ctx, nb)
}

// addProblem is the collector's type, named so the per-area checks can take
// it as a parameter.
type addProblem func(NoteID, ProblemKind, string, ...any)

// checkFrontmatter reports metadata that parsed yet means nothing valid.
func (s *Service) checkFrontmatter(n Note, add addProblem) {
	if n.malformed {
		add(n.ID, ProblemFrontmatter, "opens frontmatter with --- and never closes it, so the whole file is read as the body and its metadata is lost")
	}
	if n.Status != "" {
		if _, err := ParseStatus(string(n.Status)); err != nil {
			add(n.ID, ProblemFrontmatter, "status is %q, which is not one of draft, stable or deprecated", n.Status)
		}
	}
	if st := n.ADRStatus(); st != "" && st != ADRSuperseded {
		if _, err := ParseADRStatus(string(st)); err != nil {
			add(n.ID, ProblemFrontmatter, "adr_status is %q, which is not a decision status; a decision becomes superseded by a newer ADR naming it in supersedes", st)
		}
	}
}

// checkStale reports a note past its stale_after: the content should be
// checked before it is relied on.
func (s *Service) checkStale(n Note, add addProblem) {
	if n.Stale(s.now()) {
		add(n.ID, ProblemStale, "stale_after %s has passed; check the content and rewrite or delete the note", n.StaleAfter.Format(time.RFC3339))
	}
}

// checkLinks reports links to notes that do not exist.
func (s *Service) checkLinks(notes []Note, add addProblem) {
	known := make(map[NoteID]bool, len(notes))
	for _, n := range notes {
		known[n.ID] = true
	}
	for _, n := range notes {
		for _, id := range n.links {
			if !known[id] {
				add(n.ID, ProblemLink, "links to %q, which does not exist", id)
			}
		}
	}
}

// checkOverview holds the note "overview" to what its type promises: a reader
// who starts there learns every kind of note and every directory, and can get
// to every note by following links and backlinks. An overview of another type
// promises nothing, so a notebook opts in by writing one.
func checkOverview(notes []Note, add addProblem) {
	overview, ok := findNote(notes, overviewID)
	if !ok || overview.Type != OverviewType {
		return
	}
	kinds, dirs := map[string]int{}, map[string]int{}
	near := make(map[NoteID][]NoteID, len(notes)) // both ways along a link
	known := make(map[NoteID]bool, len(notes))
	for _, n := range notes {
		known[n.ID] = true
	}
	for _, n := range notes {
		if n.ID != overviewID {
			kinds[n.Type]++
		}
		if dir, _, nested := strings.Cut(string(n.ID), "/"); nested {
			dirs[dir+"/"]++
		}
		for _, to := range n.links {
			if !known[to] {
				continue // checkLinks reports it; it leads nowhere
			}
			near[n.ID] = append(near[n.ID], to)
			near[to] = append(near[to], n.ID)
		}
	}
	report := func(what string, counts map[string]int) {
		for _, name := range slices.Sorted(maps.Keys(counts)) {
			if !strings.Contains(overview.Body, "`"+name+"`") {
				add(overviewID, ProblemOverview, "does not say what the %s `%s` is (notes: %d); name it in backquotes", what, name, counts[name])
			}
		}
	}
	report("type", kinds)
	report("directory", dirs)

	reached := map[NoteID]bool{overviewID: true}
	for next := []NoteID{overviewID}; len(next) > 0; next = next[1:] {
		for _, id := range near[next[0]] {
			if !reached[id] {
				reached[id] = true
				next = append(next, id)
			}
		}
	}
	for _, n := range notes {
		if !reached[n.ID] {
			add(n.ID, ProblemOverview, "cannot be reached from the overview by links and backlinks; link it from a note that can")
		}
	}
}

// checkADRs reports decisions whose numbers repeat or skip, and supersession
// that only one side records.
func (s *Service) checkADRs(notes []Note, add addProblem) {
	type adr struct {
		id     NoteID
		number int
		note   Note
	}
	var adrs []adr
	seen := make(map[int]NoteID)
	for _, n := range notes {
		if n.Type != ADRType {
			continue
		}
		m := adrFile.FindStringSubmatch(string(n.ID))
		if m == nil {
			continue // an ADR whose ID carries no number is not numbered
		}
		num, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if first, dup := seen[num]; dup {
			add(n.ID, ProblemADRNumbers, "is decision %d, which %q already uses; numbers must be unique", num, first)
		} else {
			seen[num] = n.ID
		}
		adrs = append(adrs, adr{id: n.ID, number: num, note: n})
	}
	if len(adrs) == 0 {
		return
	}

	// A gap means a number was used and the decision removed, so one
	// decision can no longer be reached by its number.
	if maxNum := slices.MaxFunc(adrs, func(a, b adr) int { return a.number - b.number }).number; maxNum > 0 {
		for num := 1; num <= maxNum; num++ {
			if _, ok := seen[num]; !ok {
				add("", ProblemADRNumbers, "no decision is numbered %d, and decisions go up to %d; numbers are how one decision refers to another, so a gap is either a deleted record or a mis-numbered one", num, maxNum)
			}
		}
	}

	// Supersession is recorded on both sides: the new ADR lists what it
	// supersedes, and the old one is marked superseded with a link to it.
	sues := make(map[NoteID][]NoteID, len(notes))
	for _, n := range notes {
		for _, id := range n.supersedes() {
			sues[n.ID] = append(sues[n.ID], id)
		}
	}
	for _, a := range adrs {
		status := a.note.ADRStatus()
		back := a.note.extraScalar("superseded_by")
		switch {
		case status == ADRSuperseded && back == "":
			add(a.id, ProblemSupersession, "is marked superseded but names no superseding decision in superseded_by")
		case status != ADRSuperseded && status != "" && back != "":
			add(a.id, ProblemSupersession, "names %q in superseded_by but its status is %q; a superseded decision has status superseded", back, status)
		}
		if back != "" {
			if id, ok := noteIDFromLink(back); ok && !slices.Contains(sues[id], a.id) {
				add(a.id, ProblemSupersession, "is marked superseded by %q, which does not list it in supersedes", id)
			}
		}
	}
	for from, tos := range sues {
		for _, to := range tos {
			other, found := findNote(notes, to)
			if !found {
				add(from, ProblemSupersession, "supersedes %q, which does not exist", to)
				continue
			}
			if other.ADRStatus() != ADRSuperseded {
				add(from, ProblemSupersession, "supersedes %q, which is not marked superseded", to)
			}
		}
	}
}

// checkIndex reports an index.md that does not match the notes in the
// bundle. A missing index is reported only when there are notes to index: an
// empty notebook has nothing to list, and the server writes the index with
// the first note.
func (s *Service) checkIndex(ctx context.Context, nb NotebookID, notes []Note) (*Problem, error) {
	meta, err := s.readNotebook(ctx, nb)
	if err != nil {
		return nil, err
	}
	key := noteKey(nb, indexID)
	data, _, err := s.store.Get(ctx, key)
	if errors.Is(err, ErrNotFound) {
		if len(notes) == 0 {
			return nil, nil
		}
		return &Problem{Kind: ProblemIndex, Reason: "the bundle has no index.md; run with --fix to write one"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read index.md of notebook %q: %w", nb, err)
	}
	// The stored index is compared as a file, so an index a person edited is
	// reported as different from what the notes say.
	if string(data) == formatIndex(meta, notes) {
		return nil, nil
	}
	return &Problem{Kind: ProblemIndex, Reason: "index.md does not match the notes; run with --fix to regenerate it"}, nil
}

// noteIDFromLink reads a note ID out of a stored link target such as
// "/adr/0002-use-sqlite.md".
func noteIDFromLink(link string) (NoteID, bool) {
	link = strings.TrimSpace(strings.Trim(link, `"'`))
	link = strings.TrimSuffix(strings.TrimPrefix(link, "/"), ".md")
	id, err := ParseNoteID(link)
	if err != nil {
		return "", false
	}
	return id, true
}

// findNote returns the note with id.
func findNote(notes []Note, id NoteID) (Note, bool) {
	for _, n := range notes {
		if n.ID == id {
			return n, true
		}
	}
	return Note{}, false
}
