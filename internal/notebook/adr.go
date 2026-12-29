package notebook

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ADRType is the OKF type of an architecture decision record.
const ADRType = "ADR"

// adrDir is where a notebook keeps its decision records.
const adrDir = "adr/"

// ADRStatus is where a decision stands. It is stored in the "adr_status"
// frontmatter key; the OKF "status" key is derived from it.
type ADRStatus string

// The decision states, after Nygard's ADRs and MADR.
const (
	ADRProposed   ADRStatus = "proposed"
	ADRAccepted   ADRStatus = "accepted"
	ADRRejected   ADRStatus = "rejected"
	ADRDeprecated ADRStatus = "deprecated"
	ADRSuperseded ADRStatus = "superseded"
)

// ParseADRStatus validates s as a status a caller may set directly.
// "superseded" is not one of them: a decision becomes superseded when a
// new ADR names it in Supersedes, which records the link both ways.
func ParseADRStatus(s string) (ADRStatus, error) {
	switch st := ADRStatus(s); st {
	case ADRProposed, ADRAccepted, ADRRejected, ADRDeprecated:
		return st, nil
	case ADRSuperseded:
		return "", invalid("status", "cannot be set to superseded directly; create the replacing decision with adr_create and list this one in supersedes")
	}
	return "", invalid("status", "%q is not one of proposed, accepted, rejected, deprecated", s)
}

// okf maps a decision state onto the OKF lifecycle.
func (st ADRStatus) okf() Status {
	switch st {
	case ADRProposed:
		return StatusDraft
	case ADRAccepted:
		return StatusStable
	default:
		return StatusDeprecated
	}
}

// ADRStatus returns the note's decision state, or "" if it is not an ADR.
func (n Note) ADRStatus() ADRStatus { return ADRStatus(n.extraScalar("adr_status")) }

// supersedes returns the decisions this one replaces, from the frontmatter
// link list that adr_create writes.
func (n Note) supersedes() []NoteID {
	var ids []NoteID
	for _, f := range n.extra {
		if f.key != "supersedes" {
			continue
		}
		for _, target := range f.list() {
			if id, ok := noteIDFromLink(target); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// ADRParams describes a decision to record.
type ADRParams struct {
	Title        string
	Context      string // the forces at play: why a decision is needed
	Decision     string // what was decided
	Consequences string // what becomes easier or harder as a result
	Status       ADRStatus
	// Supersedes lists earlier decisions this one replaces, each as a note
	// ID ("adr/0002-use-sqlite") or a number ("2").
	Supersedes []string
	Change
}

var (
	adrFile = regexp.MustCompile(`^adr/(\d{4,})-`)
	nonSlug = regexp.MustCompile(`[^a-z0-9]+`)
)

const maxSlugLen = 60

// maxNumberClaims bounds how many taken ADR numbers CreateADR steps over
// before giving up: more concurrent creators than this is not a notebook.
const maxNumberClaims = 64

// CreateADR records a decision as the notebook's next numbered ADR, a note
// under "adr/" with Context, Decision and Consequences sections. Every
// decision listed in Supersedes is marked superseded and linked to the new
// one. It returns ErrNotFound if a superseded decision does not exist.
func (s *Service) CreateADR(ctx context.Context, nb NotebookID, p ADRParams) (Note, error) {
	if strings.TrimSpace(p.Title) == "" {
		return Note{}, invalid("title", "is empty")
	}
	if strings.TrimSpace(p.Decision) == "" {
		return Note{}, invalid("decision", "is empty; state what was decided")
	}
	if p.Status == "" {
		p.Status = ADRProposed
	}

	// Numbering is read-then-write. The lock keeps this process from racing
	// itself; claiming the number below settles it between processes.
	s.adrMu.Lock()
	defer s.adrMu.Unlock()

	existing, err := s.load(ctx, nb)
	if err != nil {
		return Note{}, err
	}
	var superseded []Note
	for _, ref := range p.Supersedes {
		old, err := findADR(existing, ref)
		if err != nil {
			return Note{}, err
		}
		superseded = append(superseded, old)
	}

	next := 1
	for _, n := range existing {
		if m := adrFile.FindStringSubmatch(string(n.ID)); m != nil {
			if num, err := strconv.Atoi(m[1]); err == nil && num >= next {
				next = num + 1
			}
		}
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(p.Title), "-"), "-")
	if len(slug) > maxSlugLen {
		// Cut at a word boundary so the ID does not end mid-word.
		cut := strings.LastIndexByte(slug[:maxSlugLen+1], '-')
		if cut <= 0 {
			cut = maxSlugLen // one very long word
		}
		slug = slug[:cut]
	}
	if slug == "" {
		slug = "decision"
	}

	// Two servers or commands can compute the same next number, and their
	// notes would not collide because the titles differ. So the number is
	// claimed first with a create-only write, and the loser takes the next.
	for attempt := 1; ; attempt++ {
		_, err := s.store.Put(ctx, adrNumberKey(nb, next), []byte(slug+"\n"), Cond{Absent: true})
		if err == nil {
			break
		}
		if !errors.Is(err, ErrConflict) || attempt == maxNumberClaims {
			return Note{}, fmt.Errorf("claim ADR number %d in notebook %q: %w", next, nb, err)
		}
		next++
	}

	n := Note{
		ID:     NoteID(fmt.Sprintf("%s%04d-%s", adrDir, next, slug)),
		Type:   ADRType,
		Title:  oneLine(p.Title),
		Tags:   []string{"adr"},
		Status: p.Status.okf(),
		Body:   adrBody(p),
	}
	n.Description = firstSentence(p.Decision)
	n.setExtra("adr_status", string(p.Status))
	if len(superseded) > 0 {
		links := make([]string, len(superseded))
		for i, old := range superseded {
			links[i] = old.ID.Link()
		}
		// Note IDs need no YAML quoting.
		n.setExtra("supersedes", "["+strings.Join(links, ", ")+"]")
	}
	n, err = s.put(ctx, nb, n, nil, Cond{Absent: true}, p.Actor)
	if err != nil {
		return Note{}, err
	}
	s.record(ctx, nb, "Creation", n, p.Summary, true)

	for _, old := range superseded {
		before := old
		old.Status = StatusDeprecated
		old.setExtra("adr_status", string(ADRSuperseded))
		old.setExtra("superseded_by", n.ID.Link())
		marked, err := s.put(ctx, nb, old, &before, Cond{Version: old.Version}, p.Actor)
		if err != nil {
			return Note{}, fmt.Errorf("%s was recorded, but marking %s superseded failed: %w", n.ID, old.ID, err)
		}
		s.record(ctx, nb, "Deprecation", marked, "superseded by "+string(n.ID), false)
	}
	return n, nil
}

func adrBody(p ADRParams) string {
	var b strings.Builder
	for _, sec := range []struct{ heading, text string }{
		{"Context", p.Context},
		{"Decision", p.Decision},
		{"Consequences", p.Consequences},
	} {
		if text := strings.TrimSpace(sec.text); text != "" {
			b.WriteString("# " + sec.heading + "\n\n" + text + "\n\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// firstSentence returns the first sentence of text's first paragraph on one
// line, for use as a description.
func firstSentence(text string) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n\n")
	text = oneLine(text)
	if i := strings.Index(text, ". "); i >= 0 {
		text = text[:i+1]
	}
	const limit = 200
	if len(text) > limit {
		cut := strings.LastIndexByte(text[:limit], ' ')
		if cut < 0 {
			cut = 0
		}
		text = text[:cut] + "…"
	}
	return text
}

// findADR resolves a reference to an ADR: a note ID or a decision number.
func findADR(notes []Note, ref string) (Note, error) {
	want := strings.TrimSpace(ref)
	if num, err := strconv.Atoi(strings.TrimLeft(strings.TrimPrefix(strings.ToUpper(want), "ADR-"), "0")); err == nil {
		prefix := fmt.Sprintf("%s%04d-", adrDir, num)
		for _, n := range notes {
			if strings.HasPrefix(string(n.ID), prefix) {
				return n, nil
			}
		}
		return Note{}, fmt.Errorf("ADR %d: %w", num, ErrNotFound)
	}
	id, err := ParseNoteID(want)
	if err != nil {
		return Note{}, err
	}
	for _, n := range notes {
		if n.ID == id && strings.HasPrefix(string(id), adrDir) {
			return n, nil
		}
	}
	return Note{}, fmt.Errorf("ADR %q: %w", want, ErrNotFound)
}

// SetADRStatus moves a decision to a new state, for example from proposed
// to accepted. ref is the ADR's note ID or number.
func (s *Service) SetADRStatus(ctx context.Context, nb NotebookID, ref string, status ADRStatus, c Change) (Note, error) {
	for attempt := 1; ; attempt++ {
		notes, err := s.load(ctx, nb)
		if err != nil {
			return Note{}, err
		}
		n, err := findADR(notes, ref)
		if err != nil {
			return Note{}, err
		}
		if n.ADRStatus() == ADRSuperseded {
			return Note{}, invalid("status", "%s is superseded by %s and is closed; change the newer decision instead", n.ID, n.extraScalar("superseded_by"))
		}
		before := n
		n.Status = status.okf()
		n.setExtra("adr_status", string(status))
		n, err = s.put(ctx, nb, n, &before, Cond{Version: n.Version}, c.Actor)
		if errors.Is(err, ErrConflict) && attempt < writeAttempts {
			continue
		}
		if err != nil {
			return Note{}, err
		}
		summary := "status " + string(status)
		if c.Summary != "" {
			summary += ": " + c.Summary
		}
		s.record(ctx, nb, "Update", n, summary, false)
		return n, nil
	}
}
