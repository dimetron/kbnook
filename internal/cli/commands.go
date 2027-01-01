package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/dimetron/kbnook/internal/notebook"
)

func (a *app) notebookList(ctx context.Context, args []string) error {
	f := a.flags("notebook list", "", "List the notebooks, sorted by ID. The default notebook is marked with *.", false)
	limit := f.Int("limit", 0, "max notebooks to print (default 20, max 100)")
	cursor := f.String("cursor", "", "continue a previous listing")
	if _, err := f.parse(args, 0, 0); err != nil {
		return err
	}
	svc, _, err := a.open(ctx, "") // so the default notebook is listed
	if err != nil {
		return err
	}
	nbs, next, err := svc.Notebooks(ctx, notebook.Page{Limit: *limit, Cursor: *cursor})
	if err != nil {
		return err
	}
	out := struct {
		Notebooks       []notebookView `json:"notebooks"`
		DefaultNotebook string         `json:"default_notebook"`
		NextCursor      string         `json:"next_cursor,omitempty"`
	}{make([]notebookView, len(nbs)), string(a.DefaultNotebook), next}
	for i, nb := range nbs {
		out.Notebooks[i] = viewNotebook(nb)
	}
	defer a.more(f.json, next)
	return a.emit(f.json, out, func(w io.Writer) {
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, nb := range out.Notebooks {
			mark := " "
			if nb.ID == out.DefaultNotebook {
				mark = "*"
			}
			fmt.Fprintf(tw, "%s %s\t%s\t%s\n", mark, nb.ID, nb.Title, nb.Description)
		}
		tw.Flush()
	})
}

func (a *app) notebookCreate(ctx context.Context, args []string) error {
	f := a.flags("notebook create", "<id>", "Create an empty notebook: a separate wiki with its own notes, index and log.", false)
	title := f.String("title", "", "display name (default: the ID)")
	description := f.String("description", "", "one line saying what the notebook is about")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	id, err := notebook.ParseNotebookID(pos[0])
	if err != nil {
		return err
	}
	svc, _, err := a.open(ctx, pos[0]) // a named notebook is not created by open
	if err != nil {
		return err
	}
	nb, err := svc.CreateNotebook(ctx, id, *title, *description)
	if err != nil {
		return err
	}
	return a.emit(f.json, viewNotebook(nb), func(w io.Writer) { fmt.Fprintf(w, "created notebook %s\n", nb.ID) })
}

func (a *app) notebookCheck(ctx context.Context, args []string) error {
	f := a.flags("notebook check", "", "Report what is wrong with a notebook: frontmatter that does not parse,\nlinks to notes that do not exist, ADR numbers that repeat or skip,\nsupersession recorded one way only, notes past their stale_after, an\nindex that does not match the notes, and, when the note \"overview\" has the\ntype Overview, kinds of note and directories it does not name and notes that\ncannot be reached from it. Exits nonzero when anything is found,\nso it can gate CI.\nWith --fix, regenerates the index first.", true)
	fix := f.Bool("fix", false, "regenerate index.md from the notes before checking")
	if _, err := f.parse(args, 0, 0); err != nil {
		return err
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	if *fix {
		if err := svc.Fix(ctx, nb); err != nil {
			return err
		}
	}
	problems, err := svc.Check(ctx, nb)
	if err != nil {
		return err
	}
	out := checkView{Notebook: string(nb), Problems: viewProblems(problems), Total: len(problems)}
	// A check that found nothing still prints, so a script cannot mistake a
	// silent failure for a clean notebook.
	err = a.emit(f.json, out, func(w io.Writer) {
		if len(out.Problems) == 0 {
			fmt.Fprintf(w, "%s: no problems\n", nb)
			return
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, p := range out.Problems {
			id := p.NoteID
			if id == "" {
				id = "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\n", p.Kind, id, p.Reason)
		}
		tw.Flush()
	})
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return ErrFoundProblems
	}
	return nil
}

func (a *app) noteWrite(ctx context.Context, args []string) error {
	f := a.flags("note write", "<id>", "Create a note, or replace an existing one. On an existing note, anything you\nleave out keeps its current value.", true)
	body := f.String("body", "", "markdown body")
	bodyFile := f.String("body-file", "", "read the body from this file; - is standard input")
	title := f.String("title", "", "display title (default: the body's first heading, or the ID)")
	description := f.String("description", "", "one sentence summarising the note")
	typ := f.String("type", "", "OKF concept type such as Note, Playbook or Reference (default Note)")
	tags := f.String("tags", "", "comma-separated tags; replaces the existing tags")
	status := f.String("status", "", "draft, stable (the default) or deprecated")
	staleAfter := f.String("stale-after", "", "when the note stops being trustworthy: 30d, 12h, 2w, a date, or never to clear")
	ifVersion := f.String("if-version", "", "fail if the note's version is no longer this one")
	createOnly := f.Bool("create-only", false, "fail if the note already exists")
	summary := f.String("summary", "", "one line for the notebook log saying what changed and why")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	text, err := a.text("body", *body, *bodyFile)
	if err != nil {
		return err
	}
	id, err := notebook.ParseNoteID(pos[0])
	if err != nil {
		return err
	}
	st, err := notebook.ParseStatus(*status)
	if err != nil {
		return err
	}
	p := notebook.WriteParams{
		ID:          id,
		Type:        optional(*typ),
		Title:       optional(*title),
		Description: optional(*description),
		Tags:        list(*tags),
		Body:        optional(text),
		IfVersion:   *ifVersion,
		CreateOnly:  *createOnly,
		Change:      a.change(*summary),
	}
	if st != "" {
		p.Status = &st
	}
	if *staleAfter != "" {
		at, err := notebook.ParseStaleAfter(*staleAfter, time.Now())
		if err != nil {
			return err
		}
		p.StaleAfter = &at
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	n, created, err := svc.WriteNote(ctx, nb, p)
	if err != nil {
		return err
	}
	type similarView struct {
		ID    string  `json:"id"`
		Title string  `json:"title"`
		Score float64 `json:"score"`
	}
	out := struct {
		noteView
		Created bool          `json:"created"`
		Similar []similarView `json:"similar,omitempty"`
	}{noteView: viewNote(nb, n), Created: created}
	if created {
		// The note is saved; the hint is best effort.
		similar, err := svc.Similar(ctx, nb, n)
		if err != nil {
			fmt.Fprintf(a.Stderr, "kbnook: looking for similar notes: %v\n", err)
		}
		for _, h := range similar {
			out.Similar = append(out.Similar, similarView{string(h.Note.ID), h.Note.Title, h.Score})
		}
	}
	return a.emit(f.json, out, func(w io.Writer) {
		verb := "updated"
		if created {
			verb = "created"
		}
		printSaved(w, verb, out.noteView)
		for _, s := range out.Similar {
			fmt.Fprintf(w, "similar: %s  %s  (%.2f)\n", s.ID, s.Title, s.Score)
		}
	})
}

func (a *app) noteRead(ctx context.Context, args []string) error {
	f := a.flags("note read", "<id>", "Print a note: what it is, its links and backlinks, then its body.\nThe IDs index and log print the notebook's table of contents and change history.\n--version reads an earlier version instead of the current one; note history lists them.", true)
	raw := f.Bool("raw", false, "print only the body, e.g. to save it to a file")
	version := f.String("version", "", "read this earlier version instead of the current one, from 'note history'")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	id, err := notebook.ParseNoteID(pos[0])
	if err != nil {
		return err
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	revs, err := svc.Revisions(ctx, nb, id)
	if err != nil {
		return err
	}
	historical := *version != ""
	var n notebook.Note
	if historical {
		// An earlier version is readable whether or not the note still
		// exists, so a deleted note can still be restored.
		if n, err = svc.Revision(ctx, nb, id, *version); err != nil {
			return err
		}
	} else if n, err = svc.Note(ctx, nb, id); err != nil {
		return err
	}
	out := readView{
		noteView:       viewNote(nb, n),
		Body:           n.Body,
		TotalBytes:     len(n.Body),
		Extra:          n.Extra(),
		Historical:     historical,
		Revisions:      viewRevisions(revs),
		RevisionsTotal: len(revs),
		Links:          []linkView{},
		Backlinks:      []linkView{},
	}
	if !id.Reserved() { // the index and the log are not part of the graph
		links, backlinks, err := svc.Graph(ctx, nb, n)
		if err != nil {
			return err
		}
		out.Links, out.LinksTotal = viewLinks(links), len(links)
		out.Backlinks, out.BacklinksTotal = viewLinks(backlinks), len(backlinks)
	}
	return a.emit(f.json, out, func(w io.Writer) {
		if *raw || id.Reserved() {
			io.WriteString(w, n.Body)
			return
		}
		printNote(w, out)
	})
}

func (a *app) noteHistory(ctx context.Context, args []string) error {
	f := a.flags("note history", "<id>", "List the earlier versions of a note that the server keeps, newest first.\nA change keeps the content it replaced, so nothing an agent writes is lost.\nRead one with 'note read <id> --version <version>'.", true)
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	id, err := notebook.ParseNoteID(pos[0])
	if err != nil {
		return err
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	revs, err := svc.Revisions(ctx, nb, id)
	if err != nil {
		return err
	}
	out := historyView{Notebook: string(nb), ID: string(id), Revisions: viewRevisions(revs), RevisionsTotal: len(revs)}
	return a.emit(f.json, out, func(w io.Writer) {
		if len(out.Revisions) == 0 {
			fmt.Fprintf(w, "%s has no earlier versions\n", id)
			return
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		for _, r := range out.Revisions {
			fmt.Fprintf(tw, "%s\treplaced %s\n", r.Version, r.Replaced)
		}
		tw.Flush()
	})
}

func (a *app) noteEdit(ctx context.Context, args []string) error {
	f := a.flags("note edit", "<id>", "Change part of a note's body. With --old, replace that exact text with --new;\nwithout it, append --new to the end.", true)
	oldText := f.String("old", "", "exact text to replace; must occur once unless --replace-all")
	newText := f.String("new", "", "replacement text, or the text to append; empty with --old deletes that text")
	newFile := f.String("new-file", "", "read the new text from this file; - is standard input")
	replaceAll := f.Bool("replace-all", false, "replace every occurrence of --old")
	summary := f.String("summary", "", "one line for the notebook log saying what changed and why")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	text, err := a.text("new", *newText, *newFile)
	if err != nil {
		return err
	}
	id, err := notebook.ParseNoteID(pos[0])
	if err != nil {
		return err
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	n, err := svc.EditNote(ctx, nb, notebook.EditParams{ID: id, Old: *oldText, New: text, ReplaceAll: *replaceAll, Change: a.change(*summary)})
	if err != nil {
		return err
	}
	out := viewNote(nb, n)
	return a.emit(f.json, out, func(w io.Writer) { printSaved(w, "updated", out) })
}

func (a *app) noteList(ctx context.Context, args []string) error {
	f := a.flags("note list", "", "List notes, sorted by ID: their ID, type, status and title.", true)
	prefix := f.String("prefix", "", "only notes whose ID starts with this, e.g. adr/")
	typ := f.String("type", "", "only notes of this OKF type, e.g. ADR")
	tag := f.String("tag", "", "only notes carrying this tag")
	linkedTo := f.String("linked-to", "", "only notes that link to this note: its backlinks")
	limit := f.Int("limit", 0, "max notes to print (default 20, max 100)")
	cursor := f.String("cursor", "", "continue a previous listing")
	if _, err := f.parse(args, 0, 0); err != nil {
		return err
	}
	p := notebook.ListParams{Prefix: *prefix, Type: *typ, Tag: *tag, Page: notebook.Page{Limit: *limit, Cursor: *cursor}}
	if *linkedTo != "" {
		id, err := notebook.ParseNoteID(*linkedTo)
		if err != nil {
			return &notebook.ValidationError{Field: "linked-to", Reason: "is not a valid note ID"}
		}
		p.LinkedTo = id
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	notes, next, err := svc.ListNotes(ctx, nb, p)
	if err != nil {
		return err
	}
	out := struct {
		Notes      []noteView `json:"notes"`
		NextCursor string     `json:"next_cursor,omitempty"`
	}{make([]noteView, len(notes)), next}
	for i, n := range notes {
		out.Notes[i] = viewNote(nb, n)
	}
	defer a.more(f.json, next)
	return a.emit(f.json, out, func(w io.Writer) { printNotes(w, out.Notes) })
}

func (a *app) noteSearch(ctx context.Context, args []string) error {
	f := a.flags("note search", "<query>", "Full-text search over one notebook, or several with --notebooks, by whole words and \"quoted phrases\",\nignoring case and common English endings. Rare words and matches in the title\nrank highest. A note is printed when it contains most of the terms or\nscores at least half of the best hit. English function words (how, do, the)\nare ignored outside quotes. The search is lexical.", true)
	typ := f.String("type", "", "only notes of this OKF type, e.g. ADR")
	tag := f.String("tag", "", "only notes carrying this tag")
	limit := f.Int("limit", 0, "max hits to print (default 20, max 100)")
	cursor := f.String("cursor", "", "continue a previous search")
	notebooks := f.String("notebooks", "", "search several notebooks, comma-separated, at most eight, instead of --notebook")
	pos, err := f.parse(args, 1, -1)
	if err != nil {
		return err
	}
	names := list(*notebooks)
	if len(names) > 0 && f.notebook != "" {
		return &notebook.ValidationError{Field: "notebooks", Reason: "is given together with --notebook; pass one of them"}
	}
	if len(names) == 0 {
		names = []string{f.notebook}
	}
	var (
		svc *notebook.Service
		nbs = make([]notebook.NotebookID, len(names))
	)
	for i, name := range names {
		if svc, nbs[i], err = a.open(ctx, name); err != nil {
			return err
		}
	}
	hits, next, err := svc.SearchNotebooks(ctx, nbs, notebook.SearchParams{
		Query: strings.Join(pos, " "), Type: *typ, Tag: *tag, Page: notebook.Page{Limit: *limit, Cursor: *cursor},
	})
	if err != nil {
		return err
	}
	type hitView struct {
		noteView
		Score        float64  `json:"score"`
		MatchedTerms []string `json:"matched_terms"`
		Snippet      string   `json:"snippet"`
		Start        int      `json:"start"`
		End          int      `json:"end"`
	}
	out := struct {
		Hits       []hitView `json:"hits"`
		Weak       bool      `json:"weak,omitempty"`
		NextCursor string    `json:"next_cursor,omitempty"`
	}{make([]hitView, len(hits)), *cursor == "" && notebook.Weak(hits), next}
	for i, h := range hits {
		out.Hits[i] = hitView{viewNote(h.Notebook, h.Note), h.Score, h.MatchedTerms, h.Snippet, h.Start, h.End}
	}
	defer a.more(f.json, next)
	return a.emit(f.json, out, func(w io.Writer) {
		for _, h := range out.Hits {
			id := h.ID
			if len(nbs) > 1 {
				id = h.Notebook + ":" + id
			}
			fmt.Fprintf(w, "%s  %s  (%.2f)\n", id, h.Title, h.Score)
			if snippet := strings.Join(strings.Fields(h.Snippet), " "); snippet != "" {
				fmt.Fprintf(w, "    %s\n", snippet)
			}
		}
		if out.Weak {
			fmt.Fprintln(a.Stderr, "weak: this may not answer the query; if it does not, search once more in other words")
		}
	})
}

func (a *app) noteDelete(ctx context.Context, args []string) error {
	f := a.flags("note delete", "<id>", "Delete a note permanently. For knowledge that is merely outdated, prefer\n'note write <id> --status deprecated', which keeps links and history.", true)
	summary := f.String("summary", "", "one line for the notebook log saying why it was deleted")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	id, err := notebook.ParseNoteID(pos[0])
	if err != nil {
		return err
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	if err := svc.DeleteNote(ctx, nb, id, a.change(*summary)); err != nil {
		return err
	}
	out := struct {
		Notebook string `json:"notebook"`
		Deleted  string `json:"deleted"`
	}{string(nb), string(id)}
	return a.emit(f.json, out, func(w io.Writer) { fmt.Fprintf(w, "deleted %s\n", id) })
}

func (a *app) adrCreate(ctx context.Context, args []string) error {
	f := a.flags("adr create", "<title>", "Record an architecture decision as the notebook's next numbered ADR, a note at\nadr/NNNN-title with Context, Decision and Consequences sections.", true)
	contextText := f.String("context", "", "markdown: the situation that makes a decision necessary, and the options considered")
	decision := f.String("decision", "", "markdown: what was decided; its first sentence becomes the description")
	decisionFile := f.String("decision-file", "", "read the decision from this file; - is standard input")
	consequences := f.String("consequences", "", "markdown: what becomes easier, harder or required as a result")
	status := f.String("status", "", "proposed (the default), accepted or rejected")
	supersedes := f.String("supersedes", "", "comma-separated earlier ADRs this one replaces, as numbers or note IDs")
	pos, err := f.parse(args, 1, -1)
	if err != nil {
		return err
	}
	text, err := a.text("decision", *decision, *decisionFile)
	if err != nil {
		return err
	}
	st := notebook.ADRProposed
	if *status != "" {
		if st, err = notebook.ParseADRStatus(*status); err != nil {
			return err
		}
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	n, err := svc.CreateADR(ctx, nb, notebook.ADRParams{
		Title:        strings.Join(pos, " "),
		Context:      *contextText,
		Decision:     text,
		Consequences: *consequences,
		Status:       st,
		Supersedes:   list(*supersedes),
		Change:       a.change(""),
	})
	if err != nil {
		return err
	}
	out := viewNote(nb, n)
	return a.emit(f.json, out, func(w io.Writer) { printSaved(w, "created", out) })
}

func (a *app) adrUpdate(ctx context.Context, args []string) error {
	f := a.flags("adr update", "<adr> <status>", "Change the status of an ADR, named by its number or note ID, to proposed,\naccepted, rejected or deprecated. To replace a decision, use 'adr create --supersedes'.", true)
	summary := f.String("summary", "", "one line for the notebook log saying why the status changed")
	pos, err := f.parse(args, 2, 2)
	if err != nil {
		return err
	}
	st, err := notebook.ParseADRStatus(pos[1])
	if err != nil {
		return err
	}
	svc, nb, err := a.open(ctx, f.notebook)
	if err != nil {
		return err
	}
	n, err := svc.SetADRStatus(ctx, nb, pos[0], st, a.change(*summary))
	if err != nil {
		return err
	}
	out := viewNote(nb, n)
	return a.emit(f.json, out, func(w io.Writer) { fmt.Fprintf(w, "%s is now %s\n", out.ID, out.ADRStatus) })
}
