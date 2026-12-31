package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/notebook"
)

func (h *handlers) registerNotes(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "note_write",
		Description: "Create a note, or replace an existing one, in a notebook. " +
			"A note is one markdown page about one topic, stored as an OKF concept document. Write it to make sense out of context: name things in full, and say why as well as what. " +
			"On an existing note, arguments you omit keep their current value, so you can change the title, tags or status without resending the body. " +
			"To change part of a long body use note_edit instead. Returns the note's metadata and new version, and a link to the note as a resource; when it creates a note it also returns similar, existing notes that may already record the same thing. " +
			policyStore + " " + policyFix + " " +
			`Example: {"id": "projects/kbnook/storage", "title": "kbnook storage", "description": "Why notebooks are files on disk or S3 and not a database.", "tags": ["kbnook", "decision"], "body": "# Storage\n\nNotes are OKF files because ..."}`,
		Annotations: destructive("Write note", true),
	}, h.noteWrite)

	mcp.AddTool(s, &mcp.Tool{
		Name: "note_read",
		Description: "Read one note: its metadata, its markdown body, and its place in the notebook's graph. " +
			"links are the notes it points at (missing=true where the target is not written yet) and backlinks are the notes that point at it; follow them to find related knowledge that a search by words would miss. " +
			"The IDs \"index\" and \"log\" are special: \"index\" is the notebook's table of contents (every note with its description) and \"log\" is its change history, newest first. " +
			"Every result lists revisions: the earlier versions of the note that the server keeps, newest first. Pass one of their versions as version to read what the note said then, which also works for a note that was deleted; pass that content back to note_write to restore it. " +
			"Bodies longer than max_bytes are cut; the result then has truncated=true and next_offset to continue from.",
		Annotations: readOnly("Read note"),
	}, h.noteRead)

	mcp.AddTool(s, &mcp.Tool{
		Name: "note_edit",
		Description: "Change part of a note's body without resending the rest. " +
			"With old_text, replaces that exact text with new_text; old_text must occur exactly once unless replace_all is set. " +
			"With old_text omitted, appends new_text to the end of the body, which suits journals and running logs. " +
			"Metadata is unchanged; use note_write for title, tags or status. " +
			policyFix + " " +
			`Example: {"id": "runbooks/deploy", "old_text": "Roll back with kubectl.", "new_text": "Roll back with the pipeline's revert job; kubectl skips the audit log."}`,
		Annotations: destructive("Edit note", false),
	}, h.noteEdit)

	mcp.AddTool(s, &mcp.Tool{
		Name: "note_list",
		Description: "List the notes of a notebook, sorted by ID, without their bodies. " +
			"Filter by ID prefix (a folder such as \"adr/\"), OKF type or tag, or with linked_to list every note that links to a given note, such as everything that refers to a decision. " +
			"Use it to browse; use note_search when you know words that should occur in the note.",
		Annotations: readOnly("List notes"),
	}, h.noteList)

	mcp.AddTool(s, &mcp.Tool{
		Name: "note_search",
		Description: "Full-text search over the notes of one notebook, or of several named in notebooks. " +
			policySearch + " " +
			"Matches whole words and \"quoted phrases\" in titles, descriptions, tags, IDs and bodies, ignoring case and common English endings (retry finds retries); an identifier is also found by its parts (index finds writeIndex). " +
			"Hits are ranked so that rare words and matches in the title count most. A note is returned when it contains most of the query's terms or scores at least half of the best hit; matched_terms shows which terms it has. " +
			"The search is lexical, not semantic: it does not look inside words (kube does not find kubernetes), so use the full word. " +
			"Name the subject in a few words rather than asking a whole sentence; a sentence finds the same notes, with its function words (how, do, the) ignored outside quotes, but scores lower and is more often marked weak. " +
			"weak=true means the result may not answer the query: check the hits, and if they do not, search once more in other words (a synonym, the long form of an acronym) before concluding that nothing is recorded. " +
			"Each hit has a snippet, the byte range of the match in the body, and a link to the note as a resource; call note_read for the full note. " +
			`Example: {"query": "deploy \"rollback plan\"", "notebooks": ["agent-a", "team-platform"], "limit": 5}`,
		Annotations: readOnly("Search notes"),
	}, h.noteSearch)

	mcp.AddTool(s, &mcp.Tool{
		Name: "note_delete",
		Description: "Delete a note. The deletion is recorded in the notebook's log and the content is kept as a revision, which note_read's version argument can still return; the note itself stops appearing in lists and searches. " +
			"For knowledge that is merely outdated, prefer note_write with status \"deprecated\", which keeps links and history intact.",
		Annotations: destructive("Delete note", true),
	}, h.noteDelete)
}

type noteWriteInput struct {
	Notebook    string   `json:"notebook,omitempty" jsonschema:"notebook ID; defaults to your own notebook"`
	ID          string   `json:"id" jsonschema:"note ID: a lowercase path such as projects/kbnook or people/ada; segments use letters, digits, '-', '_' and '.'"`
	Body        string   `json:"body,omitempty" jsonschema:"markdown body, at most 1 MiB; required when creating; omit to keep the existing body"`
	Title       string   `json:"title,omitempty" jsonschema:"display title; defaults to the body's first heading or the ID"`
	Description string   `json:"description,omitempty" jsonschema:"one sentence summarising the note; shown in the index and in search results"`
	Type        string   `json:"type,omitempty" jsonschema:"OKF concept type such as Note, Playbook, Reference or Person; defaults to Note"`
	Tags        []string `json:"tags,omitempty" jsonschema:"short lowercase words for cross-cutting categories; replaces the existing tags"`
	Status      string   `json:"status,omitempty" jsonschema:"OKF lifecycle: draft, stable (the default) or deprecated"`
	StaleAfter  string   `json:"stale_after,omitempty" jsonschema:"when the note stops being trustworthy, for facts that expire: a span from now (30d, 12h, 2w), a date, an RFC 3339 time, or never to clear; default is no expiry"`
	IfVersion   string   `json:"if_version,omitempty" jsonschema:"version from note_read; the write fails if the note changed since, instead of overwriting"`
	CreateOnly  bool     `json:"create_only,omitempty" jsonschema:"fail if the note already exists instead of replacing it; default false"`
	Summary     string   `json:"summary,omitempty" jsonschema:"one line for the notebook log saying what changed and why"`
}

type noteWriteOutput struct {
	noteInfo
	Created bool          `json:"created" jsonschema:"true if the note was created, false if an existing note was replaced"`
	Similar []similarNote `json:"similar,omitempty" jsonschema:"on creation only: up to three existing notes whose words overlap this note's title and description. Read them; if one already records this, merge into it with note_edit and delete the new note instead of keeping a duplicate"`
}

type similarNote struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Score float64 `json:"score" jsonschema:"overlap from 0 to 1"`
}

func (h *handlers) noteWrite(ctx context.Context, req *mcp.CallToolRequest, in noteWriteInput) (*mcp.CallToolResult, noteWriteOutput, error) {
	fail := func(err error) (*mcp.CallToolResult, noteWriteOutput, error) {
		return nil, noteWriteOutput{}, h.toolError(ctx, "note_write", err)
	}
	nb, err := h.notebookOf(ctx, in.Notebook)
	if err != nil {
		return fail(err)
	}
	id, err := notebook.ParseNoteID(in.ID)
	if err != nil {
		return fail(err)
	}
	status, err := notebook.ParseStatus(in.Status)
	if err != nil {
		return fail(err)
	}
	p := notebook.WriteParams{
		ID:         id,
		Type:       optional(in.Type),
		Title:      optional(in.Title),
		Tags:       in.Tags,
		Body:       optional(in.Body),
		IfVersion:  in.IfVersion,
		CreateOnly: in.CreateOnly,
		Change:     change(req, in.Summary),
	}
	p.Description = optional(in.Description)
	if status != "" {
		p.Status = &status
	}
	if in.StaleAfter != "" {
		at, err := notebook.ParseStaleAfter(in.StaleAfter, time.Now())
		if err != nil {
			return fail(err)
		}
		p.StaleAfter = &at
	}
	n, created, err := h.svc.WriteNote(ctx, nb, p)
	if err != nil {
		return fail(err)
	}
	out := noteWriteOutput{noteInfo: infoOf(nb, n), Created: created}
	if created {
		// The note is saved; a failure to look for its neighbours must not
		// turn that into an error, so the hint is left out instead.
		similar, err := h.svc.Similar(ctx, nb, n)
		if err != nil {
			h.log.WarnContext(ctx, "looking for similar notes", "notebook", nb, "note", n.ID, "err", err)
		}
		for _, hit := range similar {
			out.Similar = append(out.Similar, similarNote{ID: string(hit.Note.ID), Title: hit.Note.Title, Score: hit.Score})
		}
	}
	res, err := withLinks(out, noteLink(nb, n))
	return res, out, err
}

// optional maps an omitted string argument to nil.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

const (
	defaultReadBytes = 32_000
	maxReadBytes     = 200_000
)

type noteReadInput struct {
	Notebook string `json:"notebook,omitempty" jsonschema:"notebook ID; defaults to your own notebook"`
	ID       string `json:"id" jsonschema:"note ID from note_list, note_search or a link; or index or log"`
	Version  string `json:"version,omitempty" jsonschema:"read this earlier version of the note instead of the current one: take it from a revision in an earlier result. Works for a deleted note too"`
	Offset   int    `json:"offset,omitempty" jsonschema:"byte offset into the body to start from; use next_offset from a truncated read; default 0"`
	MaxBytes int    `json:"max_bytes,omitempty" jsonschema:"max bytes of body to return, default 32000, max 200000"`
}

// revisionInfo is one earlier version of the note: what the note said before
// a change replaced that content. The list is taken from the stored keys, so
// it costs no body reads; read one with version to see what it said.
type revisionInfo struct {
	Version  string `json:"version" jsonschema:"the version of this earlier content; pass it as version to note_read to read what the note said then"`
	Replaced string `json:"replaced_at" jsonschema:"RFC 3339 time this content was replaced by a newer version"`
}

type noteReadOutput struct {
	noteInfo
	Body       string            `json:"body" jsonschema:"markdown body, or the requested part of it"`
	TotalBytes int               `json:"total_bytes" jsonschema:"size of the whole body in bytes"`
	Truncated  bool              `json:"truncated" jsonschema:"true if the body continues past what was returned"`
	NextOffset int               `json:"next_offset,omitempty" jsonschema:"when truncated: pass as offset to read on"`
	Extra      map[string]string `json:"extra,omitempty" jsonschema:"other OKF frontmatter of the note as raw YAML, e.g. sources, verified, supersedes"`

	// Historical is true when the body is an earlier version of the note,
	// asked for with version, and not the content the note holds now.
	Historical bool `json:"historical,omitempty" jsonschema:"true when this is an earlier version of the note, read with version; the other fields describe that version too"`

	Revisions      []revisionInfo `json:"revisions" jsonschema:"earlier versions still kept, newest first, at most 20; empty on a note that never changed. Read one with version"`
	RevisionsTotal int            `json:"revisions_total" jsonschema:"number of earlier versions kept"`

	Links          []linkInfo `json:"links" jsonschema:"notes this note links to, sorted by ID, at most 50"`
	LinksTotal     int        `json:"links_total" jsonschema:"number of notes this note links to"`
	Backlinks      []linkInfo `json:"backlinks" jsonschema:"notes that link to this note, sorted by ID, at most 50; page through all of them with note_list linked_to"`
	BacklinksTotal int        `json:"backlinks_total" jsonschema:"number of notes that link to this note"`
}

// linkInfo is the note at the other end of a link.
type linkInfo struct {
	ID      string `json:"id" jsonschema:"note ID; pass it to note_read"`
	Title   string `json:"title,omitempty"`
	Missing bool   `json:"missing,omitempty" jsonschema:"true if no note with this ID exists yet"`
}

// maxLinks bounds each list of links in a note_read result.
const maxLinks = 50

func linkInfos(links []notebook.Link) []linkInfo {
	out := make([]linkInfo, 0, min(len(links), maxLinks))
	for _, l := range links[:min(len(links), maxLinks)] {
		out = append(out, linkInfo{ID: string(l.ID), Title: l.Title, Missing: l.Missing})
	}
	return out
}

func (h *handlers) noteRead(ctx context.Context, _ *mcp.CallToolRequest, in noteReadInput) (*mcp.CallToolResult, noteReadOutput, error) {
	fail := func(err error) (*mcp.CallToolResult, noteReadOutput, error) {
		return nil, noteReadOutput{}, h.toolError(ctx, "note_read", err)
	}
	nb, err := h.notebookOf(ctx, in.Notebook)
	if err != nil {
		return fail(err)
	}
	id, err := notebook.ParseNoteID(in.ID)
	if err != nil {
		return fail(err)
	}
	revs, err := h.svc.Revisions(ctx, nb, id)
	if err != nil {
		return fail(err)
	}
	var n notebook.Note
	if in.Version != "" {
		// An earlier version is readable whether or not the note still
		// exists, so a deleted note can still be restored.
		if n, err = h.svc.Revision(ctx, nb, id, in.Version); err != nil {
			return nil, noteReadOutput{}, h.revisionError(id, in.Version, revs, err)
		}
	} else if n, err = h.svc.Note(ctx, nb, id); err != nil {
		return nil, noteReadOutput{}, h.noteReadError(ctx, id, revs, err)
	}
	historical := in.Version != ""
	if in.Offset < 0 || in.Offset > len(n.Body) {
		return fail(&notebook.ValidationError{Field: "offset", Reason: "is outside the body; use 0 or a next_offset returned by note_read"})
	}
	limit := in.MaxBytes
	if limit <= 0 {
		limit = defaultReadBytes
	}
	limit = min(limit, maxReadBytes)

	start, end := cutBody(n.Body, in.Offset, limit)
	out := noteReadOutput{
		noteInfo:       infoOf(nb, n),
		Body:           n.Body[start:end],
		TotalBytes:     len(n.Body),
		Extra:          n.Extra(),
		Historical:     historical,
		Revisions:      []revisionInfo{},
		RevisionsTotal: len(revs),
		Links:          []linkInfo{},
		Backlinks:      []linkInfo{},
	}
	for _, r := range revs {
		out.Revisions = append(out.Revisions, revisionInfo{
			Version:  r.Version,
			Replaced: r.At.UTC().Format(time.RFC3339),
		})
	}
	if !id.Reserved() { // the index and the log are not part of the graph
		links, backlinks, err := h.svc.Graph(ctx, nb, n)
		if err != nil {
			return fail(err)
		}
		out.Links, out.LinksTotal = linkInfos(links), len(links)
		out.Backlinks, out.BacklinksTotal = linkInfos(backlinks), len(backlinks)
	}
	if end < len(n.Body) {
		out.Truncated, out.NextOffset = true, end
		out.Body += "\n[truncated: call note_read again with offset=next_offset for the rest]"
	}
	return nil, out, nil
}

type noteEditInput struct {
	Notebook   string `json:"notebook,omitempty" jsonschema:"notebook ID; defaults to your own notebook"`
	ID         string `json:"id" jsonschema:"ID of an existing note"`
	OldText    string `json:"old_text,omitempty" jsonschema:"exact text in the body to replace, including whitespace; omit to append new_text at the end"`
	NewText    string `json:"new_text,omitempty" jsonschema:"replacement text, or the text to append; omit together with a given old_text to delete that text"`
	ReplaceAll bool   `json:"replace_all,omitempty" jsonschema:"replace every occurrence of old_text instead of requiring exactly one; default false"`
	Summary    string `json:"summary,omitempty" jsonschema:"one line for the notebook log saying what changed and why"`
}

// noteReadError reports why a note could not be read. A deleted note whose
// revisions are still kept says so: its content is one version argument away
// and can be restored, so the model must not conclude it is lost.
func (h *handlers) noteReadError(ctx context.Context, id notebook.NoteID, revs []notebook.Revision, err error) error {
	if errors.Is(err, notebook.ErrNotFound) && len(revs) > 0 {
		return fmt.Errorf("note %q was deleted, but %d earlier version(s) are still kept: call note_read with id %q and version %q to read the last one, and note_write that content to restore the note",
			id, len(revs), id, revs[0].Version)
	}
	return h.toolError(ctx, "note_read", err)
}

// revisionError reports an unknown version, naming the ones that exist so
// the model can retry with a real one instead of guessing.
func (h *handlers) revisionError(id notebook.NoteID, version string, revs []notebook.Revision, err error) error {
	if !errors.Is(err, notebook.ErrNotFound) {
		return err
	}
	if len(revs) == 0 {
		return fmt.Errorf("note %q has no kept earlier versions; call note_read without version for its current content", id)
	}
	known := make([]string, len(revs))
	for i, r := range revs {
		known[i] = r.Version
	}
	return fmt.Errorf("note %q has no revision %q; the versions kept are %s", id, version, strings.Join(known, ", "))
}

func (h *handlers) noteEdit(ctx context.Context, req *mcp.CallToolRequest, in noteEditInput) (*mcp.CallToolResult, noteInfo, error) {
	fail := func(err error) (*mcp.CallToolResult, noteInfo, error) {
		return nil, noteInfo{}, h.toolError(ctx, "note_edit", err)
	}
	nb, err := h.notebookOf(ctx, in.Notebook)
	if err != nil {
		return fail(err)
	}
	id, err := notebook.ParseNoteID(in.ID)
	if err != nil {
		return fail(err)
	}
	n, err := h.svc.EditNote(ctx, nb, notebook.EditParams{
		ID: id, Old: in.OldText, New: in.NewText, ReplaceAll: in.ReplaceAll, Change: change(req, in.Summary),
	})
	if err != nil {
		return fail(err)
	}
	out := infoOf(nb, n)
	res, err := withLinks(out, noteLink(nb, n))
	return res, out, err
}

type noteListInput struct {
	Notebook string `json:"notebook,omitempty" jsonschema:"notebook ID; defaults to your own notebook"`
	Prefix   string `json:"prefix,omitempty" jsonschema:"only notes whose ID starts with this, e.g. adr/ or projects/"`
	Type     string `json:"type,omitempty" jsonschema:"only notes of this OKF type, e.g. ADR"`
	Tag      string `json:"tag,omitempty" jsonschema:"only notes carrying this tag"`
	LinkedTo string `json:"linked_to,omitempty" jsonschema:"only notes that link to this note ID: its backlinks"`
	Limit    int    `json:"limit,omitempty" jsonschema:"max notes to return, default 20, max 100"`
	Cursor   string `json:"cursor,omitempty" jsonschema:"next_cursor from a previous call"`
}

type noteListOutput struct {
	Notes      []noteInfo `json:"notes"`
	NextCursor string     `json:"next_cursor,omitempty" jsonschema:"pass as cursor to get the next page; absent on the last page"`
}

func (h *handlers) noteList(ctx context.Context, _ *mcp.CallToolRequest, in noteListInput) (*mcp.CallToolResult, noteListOutput, error) {
	fail := func(err error) (*mcp.CallToolResult, noteListOutput, error) {
		return nil, noteListOutput{}, h.toolError(ctx, "note_list", err)
	}
	nb, err := h.notebookOf(ctx, in.Notebook)
	if err != nil {
		return fail(err)
	}
	p := notebook.ListParams{
		Prefix: in.Prefix, Type: in.Type, Tag: in.Tag, Page: notebook.Page{Limit: in.Limit, Cursor: in.Cursor},
	}
	if in.LinkedTo != "" {
		if p.LinkedTo, err = notebook.ParseNoteID(in.LinkedTo); err != nil {
			return fail(&notebook.ValidationError{Field: "linked_to", Reason: "is not a valid note ID; pass an ID from note_list or note_search"})
		}
	}
	notes, next, err := h.svc.ListNotes(ctx, nb, p)
	if err != nil {
		return fail(err)
	}
	out := noteListOutput{Notes: make([]noteInfo, len(notes)), NextCursor: next}
	for i, n := range notes {
		out.Notes[i] = infoOf(nb, n)
	}
	return nil, out, nil
}

type noteSearchInput struct {
	Notebook  string   `json:"notebook,omitempty" jsonschema:"notebook ID to search; defaults to your own notebook"`
	Notebooks []string `json:"notebooks,omitempty" jsonschema:"search several notebooks in one call, at most eight, instead of notebook; each hit names its notebook. For example your own and a shared one"`
	Query     string   `json:"query" jsonschema:"words and quoted phrases to look for, e.g. deploy \"rollback plan\""`
	Type      string   `json:"type,omitempty" jsonschema:"only notes of this OKF type, e.g. ADR"`
	Tag       string   `json:"tag,omitempty" jsonschema:"only notes carrying this tag"`
	Limit     int      `json:"limit,omitempty" jsonschema:"max hits to return, default 20, max 100"`
	Cursor    string   `json:"cursor,omitempty" jsonschema:"next_cursor from a previous call"`
}

type noteHit struct {
	noteInfo
	Score        float64  `json:"score" jsonschema:"relevance from 0 to 1: how much of the query the note covers, rare terms counting most; 1 is a note whose title is the query"`
	MatchedTerms []string `json:"matched_terms" jsonschema:"the query terms found in this note; fewer than you asked for means a partial match"`
	Snippet      string   `json:"snippet" jsonschema:"body text around the first match"`
	Start        int      `json:"start" jsonschema:"byte offset in the body where the match begins; pass as offset to note_read"`
	End          int      `json:"end" jsonschema:"byte offset in the body where the match ends; 0 with start 0 means only metadata matched"`
}

type noteSearchOutput struct {
	Hits       []noteHit `json:"hits"`
	Weak       bool      `json:"weak,omitempty" jsonschema:"true when nothing was found or even the best hit scores below 0.5, so these notes may not answer the query: check them, and if they do not, search once more in other words before treating it as not recorded; judged on the first page only"`
	NextCursor string    `json:"next_cursor,omitempty" jsonschema:"pass as cursor to get the next page; absent on the last page"`
}

func (h *handlers) noteSearch(ctx context.Context, _ *mcp.CallToolRequest, in noteSearchInput) (*mcp.CallToolResult, noteSearchOutput, error) {
	fail := func(err error) (*mcp.CallToolResult, noteSearchOutput, error) {
		return nil, noteSearchOutput{}, h.toolError(ctx, "note_search", err)
	}
	if in.Notebook != "" && len(in.Notebooks) > 0 {
		return fail(&notebook.ValidationError{Field: "notebooks", Reason: "is given together with notebook; pass one of them"})
	}
	names := in.Notebooks
	if len(names) == 0 {
		names = []string{in.Notebook}
	}
	nbs := make([]notebook.NotebookID, len(names))
	for i, name := range names {
		nb, err := h.notebookOf(ctx, name)
		if err != nil {
			return fail(err)
		}
		nbs[i] = nb
	}
	hits, next, err := h.svc.SearchNotebooks(ctx, nbs, notebook.SearchParams{
		Query: in.Query, Type: in.Type, Tag: in.Tag, Page: notebook.Page{Limit: in.Limit, Cursor: in.Cursor},
	})
	if err != nil {
		return fail(err)
	}
	out := noteSearchOutput{Hits: make([]noteHit, len(hits)), NextCursor: next}
	out.Weak = in.Cursor == "" && notebook.Weak(hits)
	links := make([]*mcp.ResourceLink, len(hits))
	for i, hit := range hits {
		out.Hits[i] = noteHit{noteInfo: infoOf(hit.Notebook, hit.Note), Score: hit.Score, MatchedTerms: hit.MatchedTerms, Snippet: hit.Snippet, Start: hit.Start, End: hit.End}
		links[i] = noteLink(hit.Notebook, hit.Note)
	}
	res, err := withLinks(out, links...)
	return res, out, err
}

type noteDeleteInput struct {
	Notebook string `json:"notebook,omitempty" jsonschema:"notebook ID; defaults to your own notebook"`
	ID       string `json:"id" jsonschema:"ID of the note to delete"`
	Summary  string `json:"summary,omitempty" jsonschema:"one line for the notebook log saying why it was deleted"`
}

type noteDeleteOutput struct {
	Notebook string `json:"notebook"`
	Deleted  string `json:"deleted" jsonschema:"ID of the deleted note"`
}

func (h *handlers) noteDelete(ctx context.Context, req *mcp.CallToolRequest, in noteDeleteInput) (*mcp.CallToolResult, noteDeleteOutput, error) {
	fail := func(err error) (*mcp.CallToolResult, noteDeleteOutput, error) {
		return nil, noteDeleteOutput{}, h.toolError(ctx, "note_delete", err)
	}
	nb, err := h.notebookOf(ctx, in.Notebook)
	if err != nil {
		return fail(err)
	}
	id, err := notebook.ParseNoteID(in.ID)
	if err != nil {
		return fail(err)
	}
	if err := h.svc.DeleteNote(ctx, nb, id, change(req, in.Summary)); err != nil {
		return fail(err)
	}
	return nil, noteDeleteOutput{Notebook: string(nb), Deleted: string(id)}, nil
}

// cutBody returns the byte range of body that starts at or after offset and
// holds at most limit bytes, cut on rune boundaries so a part is always valid
// UTF-8.
func cutBody(body string, offset, limit int) (start, end int) {
	start = offset
	for start < len(body) && !utf8.RuneStart(body[start]) {
		start++
	}
	end = min(start+limit, len(body))
	for end < len(body) && !utf8.RuneStart(body[end]) {
		end--
	}
	return start, end
}
