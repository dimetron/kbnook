package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/dimetron/kbnook/internal/notebook"
)

// The JSON shapes below use the field names of the matching MCP tool
// results, so a script reads the same data from either surface.

type notebookView struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	CreatedAt   string `json:"created_at"`
}

func viewNotebook(nb notebook.Notebook) notebookView {
	return notebookView{ID: string(nb.ID), Title: nb.Title, Description: nb.Description, CreatedAt: nb.Created.Format(time.RFC3339)}
}

type noteView struct {
	Notebook    string   `json:"notebook"`
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags"`
	Status      string   `json:"status"`
	ADRStatus   string   `json:"adr_status,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
	StaleAfter  string   `json:"stale_after,omitempty"`
	Stale       bool     `json:"stale"`
	UpdatedBy   string   `json:"updated_by,omitempty"`
	Version     string   `json:"version"`
}

func viewNote(nb notebook.NotebookID, n notebook.Note) noteView {
	v := noteView{
		Notebook:    string(nb),
		ID:          string(n.ID),
		Type:        n.Type,
		Title:       n.Title,
		Description: n.Description,
		Tags:        append([]string{}, n.Tags...),
		Status:      string(n.Status),
		ADRStatus:   string(n.ADRStatus()),
		UpdatedBy:   n.GeneratedBy,
		Version:     n.Version,
	}
	if v.Status == "" {
		v.Status = string(notebook.StatusStable)
	}
	if !n.Updated.IsZero() {
		v.UpdatedAt = n.Updated.Format(time.RFC3339)
	}
	if !n.StaleAfter.IsZero() {
		v.StaleAfter = n.StaleAfter.Format(time.RFC3339)
		v.Stale = n.Stale(time.Now())
	}
	return v
}

// state is the status a person cares about: the decision status of an ADR,
// the lifecycle status of any other note, flagged when the note is stale.
func (v noteView) state() string {
	s := v.Status
	if v.ADRStatus != "" {
		s = v.ADRStatus
	}
	if v.Stale {
		s += " (stale)"
	}
	return s
}

type linkView struct {
	ID      string `json:"id"`
	Title   string `json:"title,omitempty"`
	Missing bool   `json:"missing,omitempty"`
}

func viewLinks(links []notebook.Link) []linkView {
	out := make([]linkView, len(links))
	for i, l := range links {
		out[i] = linkView{ID: string(l.ID), Title: l.Title, Missing: l.Missing}
	}
	return out
}

// revisionView is one earlier version of a note, in the shape note_read
// returns it.
type revisionView struct {
	Version  string `json:"version"`
	Replaced string `json:"replaced_at"`
}

func viewRevisions(revs []notebook.Revision) []revisionView {
	out := make([]revisionView, len(revs))
	for i, r := range revs {
		out[i] = revisionView{Version: r.Version, Replaced: r.At.UTC().Format(time.RFC3339)}
	}
	return out
}

// historyView is what 'note history --json' prints.
type historyView struct {
	Notebook       string         `json:"notebook"`
	ID             string         `json:"id"`
	Revisions      []revisionView `json:"revisions"`
	RevisionsTotal int            `json:"revisions_total"`
}

type readView struct {
	noteView
	Body           string            `json:"body"`
	TotalBytes     int               `json:"total_bytes"`
	Truncated      bool              `json:"truncated"` // always false: a command reads a note whole (ADR 8)
	Extra          map[string]string `json:"extra,omitempty"`
	Historical     bool              `json:"historical,omitempty"`
	Revisions      []revisionView    `json:"revisions"`
	RevisionsTotal int               `json:"revisions_total"`
	Links          []linkView        `json:"links"`
	LinksTotal     int               `json:"links_total"`
	Backlinks      []linkView        `json:"backlinks"`
	BacklinksTotal int               `json:"backlinks_total"`
}

// printNote writes a note for reading: what it is, how it connects, then
// its body.
func printNote(w io.Writer, v readView) {
	fmt.Fprintf(w, "%s  %s  %s\n", v.ID, v.Type, v.state())
	field := func(name, value string) {
		if value != "" {
			fmt.Fprintf(w, "%-12s %s\n", name+":", value)
		}
	}
	field("Title", v.Title)
	field("Description", v.Description)
	field("Tags", strings.Join(v.Tags, ", "))
	updated := v.UpdatedAt
	if v.UpdatedBy != "" {
		updated = strings.TrimSpace(updated + " by " + v.UpdatedBy)
	}
	field("Updated", updated)
	field("Stale after", v.StaleAfter)
	field("Version", v.Version)
	if v.Historical {
		field("Reading", "an earlier version, not the note's current content")
	}
	if v.RevisionsTotal > 0 {
		field("Revisions", strconv.Itoa(v.RevisionsTotal)+" kept; 'kbnook note history' lists them")
	}
	field("Links", linkLine(v.Links))
	field("Backlinks", linkLine(v.Backlinks))
	fmt.Fprintln(w)
	fmt.Fprint(w, v.Body)
	if !strings.HasSuffix(v.Body, "\n") {
		fmt.Fprintln(w)
	}
}

func linkLine(links []linkView) string {
	ids := make([]string, len(links))
	for i, l := range links {
		ids[i] = l.ID
		if l.Missing {
			ids[i] += " (missing)"
		}
	}
	return strings.Join(ids, ", ")
}

// printNotes writes one aligned row per note.
func printNotes(w io.Writer, notes []noteView) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, n := range notes {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", n.ID, n.Type, n.state(), n.Title)
	}
	tw.Flush()
}

// printSaved confirms a write in one line.
func printSaved(w io.Writer, verb string, v noteView) {
	fmt.Fprintf(w, "%s %s (version %s)\n", verb, v.ID, v.Version)
}

// problemView is one thing a check found, in the shape a person reads.
type problemView struct {
	Kind   string `json:"kind"`
	NoteID string `json:"note_id,omitempty"`
	Reason string `json:"reason"`
}

func viewProblems(problems []notebook.Problem) []problemView {
	out := make([]problemView, len(problems))
	for i, p := range problems {
		out[i] = problemView{Kind: string(p.Kind), NoteID: p.NoteID, Reason: p.Reason}
	}
	return out
}

// checkView is what 'notebook check --json' prints.
type checkView struct {
	Notebook string        `json:"notebook"`
	Problems []problemView `json:"problems"`
	Total    int           `json:"total"`
}
