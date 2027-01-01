package notebook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MaxBodyBytes is the largest note body the service accepts.
const MaxBodyBytes = 1 << 20

// loadConcurrency bounds how many notes are fetched from the store at once.
const loadConcurrency = 8

// writeAttempts bounds how often a read-modify-write is retried after
// another writer got in between.
const writeAttempts = 4

// Notebook is a named OKF bundle: the unit of isolation. Every agent that
// uses kbnook as memory gets its own.
type Notebook struct {
	ID          NotebookID `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	Created     time.Time  `json:"created"`
}

// Service implements the notebook operations on top of a Store. It is safe
// for concurrent use.
type Service struct {
	store Store
	log   *slog.Logger
	now   func() time.Time

	adrMu sync.Mutex // serialises ADR numbering within this process

	mu        sync.Mutex // guards notebooks and notes
	notebooks map[NotebookID]Notebook
	notes     map[NotebookID]map[NoteID]Note // parsed notes, reused while their version is unchanged
}

// Option configures a Service.
type Option func(*Service)

// WithLogger sets where the service reports failures it absorbs, such as a
// log.md entry that could not be written. The default discards them.
func WithLogger(l *slog.Logger) Option { return func(s *Service) { s.log = l } }

// WithClock replaces time.Now, for tests.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// NewService returns a Service persisting to store.
func NewService(store Store, opts ...Option) *Service {
	s := &Service{
		store:     store,
		log:       slog.New(slog.DiscardHandler),
		now:       time.Now,
		notebooks: make(map[NotebookID]Notebook),
		notes:     make(map[NotebookID]map[NoteID]Note),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// CreateNotebook creates an empty notebook. It returns ErrConflict if the ID
// is taken.
func (s *Service) CreateNotebook(ctx context.Context, id NotebookID, title, description string) (Notebook, error) {
	if title == "" {
		title = string(id)
	}
	nb := Notebook{ID: id, Title: title, Description: description, Created: s.now().UTC().Truncate(time.Second)}
	data, _ := json.MarshalIndent(nb, "", "  ") // strings and a time: encoding cannot fail
	_, err := s.store.Put(ctx, notebookKey(id), append(data, '\n'), Cond{Absent: true})
	if errors.Is(err, ErrConflict) {
		return Notebook{}, fmt.Errorf("notebook %q already exists: %w", id, ErrConflict)
	}
	if err != nil {
		return Notebook{}, fmt.Errorf("create notebook %q: %w", id, err)
	}
	s.remember(nb)
	return nb, nil
}

// EnsureNotebook returns the notebook with the given ID, creating it if it
// does not exist. It is how an agent's own notebook comes into being on
// first use.
func (s *Service) EnsureNotebook(ctx context.Context, id NotebookID) (Notebook, error) {
	nb, err := s.Notebook(ctx, id)
	if !errors.Is(err, ErrNotFound) {
		return nb, err
	}
	nb, err = s.CreateNotebook(ctx, id, "", "")
	if errors.Is(err, ErrConflict) { // created concurrently
		return s.Notebook(ctx, id)
	}
	return nb, err
}

// Notebook returns one notebook, or ErrNotFound.
func (s *Service) Notebook(ctx context.Context, id NotebookID) (Notebook, error) {
	s.mu.Lock()
	nb, ok := s.notebooks[id]
	s.mu.Unlock()
	if ok {
		return nb, nil
	}
	return s.readNotebook(ctx, id)
}

// readNotebook reads a notebook's metadata from the store. The index has its
// title, and a git pull can change both beside a running server.
func (s *Service) readNotebook(ctx context.Context, id NotebookID) (Notebook, error) {
	var nb Notebook
	data, _, err := s.store.Get(ctx, notebookKey(id))
	if errors.Is(err, ErrNotFound) {
		return Notebook{}, fmt.Errorf("notebook %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return Notebook{}, fmt.Errorf("notebook %q: %w", id, err)
	}
	if err := json.Unmarshal(data, &nb); err != nil {
		return Notebook{}, fmt.Errorf("notebook %q: decode metadata: %w", id, err)
	}
	nb.ID = id
	s.remember(nb)
	return nb, nil
}

func (s *Service) remember(nb Notebook) {
	s.mu.Lock()
	s.notebooks[nb.ID] = nb
	s.mu.Unlock()
}

// Notebooks returns one page of the notebooks, sorted by ID, and the cursor
// of the next page.
func (s *Service) Notebooks(ctx context.Context, p Page) ([]Notebook, string, error) {
	objects, err := s.store.List(ctx, notebookPrefix)
	if err != nil {
		return nil, "", fmt.Errorf("list notebooks: %w", err)
	}
	var nbs []Notebook
	for _, o := range objects {
		name, ok := strings.CutSuffix(strings.TrimPrefix(o.Key, notebookPrefix), ".json")
		if !ok {
			continue
		}
		id, err := ParseNotebookID(name)
		if err != nil {
			continue // a stray file, not a notebook
		}
		nb, err := s.Notebook(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue // deleted since the listing
		}
		if err != nil {
			return nil, "", err
		}
		nbs = append(nbs, nb)
	}
	return paginate(nbs, p)
}

// Note returns one note, or ErrNotFound. Reserved IDs ("index", "log") are
// readable: they return the bundle's OKF index and update log. The index is
// made from the notes as they are now, so files that were copied or edited
// behind the server's back are in it (ADR 15).
func (s *Service) Note(ctx context.Context, nb NotebookID, id NoteID) (Note, error) {
	if _, err := s.Notebook(ctx, nb); err != nil {
		return Note{}, err
	}
	if id == indexID {
		return s.currentIndex(ctx, nb)
	}
	return s.note(ctx, nb, id)
}

func (s *Service) note(ctx context.Context, nb NotebookID, id NoteID) (Note, error) {
	data, version, err := s.store.Get(ctx, noteKey(nb, id))
	if errors.Is(err, ErrNotFound) {
		return Note{}, fmt.Errorf("note %q in notebook %q: %w", id, nb, ErrNotFound)
	}
	if err != nil {
		return Note{}, fmt.Errorf("note %q in notebook %q: %w", id, nb, err)
	}
	return parseNote(id, data, version), nil
}

// WriteParams describes a note to create or replace. On an existing note a
// nil pointer or nil Tags keeps the current value, so metadata can change
// without resending the body.
type WriteParams struct {
	ID          NoteID
	Type        *string
	Title       *string
	Description *string
	Tags        []string
	Status      *Status
	// StaleAfter sets when the note expires; a pointer to the zero time
	// clears the expiry.
	StaleAfter *time.Time
	Body       *string
	// IfVersion makes the write fail with ErrConflict unless the stored
	// note still has this version.
	IfVersion string
	// CreateOnly makes the write fail with ErrConflict if the note exists.
	CreateOnly bool
	Change
}

// Change says who is changing a notebook and why; it ends up in the note's
// "generated" frontmatter and in the bundle's log.md.
type Change struct {
	Actor   string // OKF actor, e.g. "claude-code/2.1" or "human:ada"
	Summary string // optional one-line reason
}

// WriteNote creates or replaces a note and reports whether it was created.
func (s *Service) WriteNote(ctx context.Context, nb NotebookID, p WriteParams) (Note, bool, error) {
	if p.ID.Reserved() {
		return Note{}, false, invalid("id", "%q is maintained by the server and is read-only; write to another ID", p.ID)
	}
	if p.Body != nil && len(*p.Body) > MaxBodyBytes {
		return Note{}, false, invalid("body", "is %d bytes; the limit is %d. Split it into several notes", len(*p.Body), MaxBodyBytes)
	}
	tags, err := normalizeTags(p.Tags)
	if err != nil {
		return Note{}, false, err
	}
	if _, err := s.Notebook(ctx, nb); err != nil {
		return Note{}, false, err
	}

	for attempt := 1; ; attempt++ {
		n, err := s.note(ctx, nb, p.ID)
		created := errors.Is(err, ErrNotFound)
		if err != nil && !created {
			return Note{}, false, err
		}
		cond := Cond{Version: n.Version}
		switch {
		case created && p.IfVersion != "":
			return Note{}, false, fmt.Errorf("note %q no longer exists: %w", p.ID, ErrConflict)
		case created && p.Body == nil:
			return Note{}, false, invalid("body", "is required to create note %q", p.ID)
		case created:
			n = Note{ID: p.ID, Type: DefaultType}
			cond = Cond{Absent: true}
		case p.CreateOnly:
			return Note{}, false, fmt.Errorf("note %q already exists: %w", p.ID, ErrConflict)
		case p.IfVersion != "" && p.IfVersion != n.Version:
			return Note{}, false, fmt.Errorf("note %q changed since version %s: %w", p.ID, p.IfVersion, ErrConflict)
		}
		before := n

		if p.Type != nil && *p.Type != "" {
			n.Type = *p.Type
		}
		if p.Body != nil {
			n.Body = *p.Body
		}
		if p.Title != nil && oneLine(*p.Title) != "" {
			n.Title = oneLine(*p.Title)
		} else if created {
			n.Title = deriveTitle(n.ID, n.Body)
		}
		if p.Description != nil {
			n.Description = oneLine(*p.Description)
		}
		if p.StaleAfter != nil {
			n.StaleAfter = *p.StaleAfter
		}
		if p.Tags != nil {
			n.Tags = tags
		}
		if p.Status != nil {
			n.Status = *p.Status
		}

		var prev *Note
		if !created {
			prev = &before
		}
		n, err = s.put(ctx, nb, n, prev, cond, p.Actor)
		if errors.Is(err, ErrConflict) && p.IfVersion == "" && !p.CreateOnly && attempt < writeAttempts {
			continue // someone else wrote in between; redo the merge
		}
		if err != nil {
			return Note{}, false, err
		}
		verb := "Update"
		if created {
			verb = "Creation"
		}
		reindex := created || before.Title != n.Title || before.Description != n.Description
		s.record(ctx, nb, verb, n, p.Summary, reindex)
		return n, created, nil
	}
}

// put stamps and stores a note.
// put stamps and stores a note. prev is the note this write replaces, or nil
// when the note is new: its content is archived first, so a change can be
// undone. Archiving before the write means a failure loses no memory.
func (s *Service) put(ctx context.Context, nb NotebookID, n Note, prev *Note, cond Cond, actor string) (Note, error) {
	if prev != nil {
		if err := s.archive(ctx, nb, *prev); err != nil {
			return Note{}, err
		}
	}
	n.GeneratedBy = actor
	n.Updated = s.now().UTC().Truncate(time.Second)
	version, err := s.store.Put(ctx, noteKey(nb, n.ID), n.format(), cond)
	if errors.Is(err, ErrConflict) {
		return Note{}, fmt.Errorf("note %q in notebook %q was changed by another writer: %w", n.ID, nb, ErrConflict)
	}
	if err != nil {
		return Note{}, fmt.Errorf("write note %q in notebook %q: %w", n.ID, nb, err)
	}
	n.Version = version
	n.links = extractLinks(n)
	n.words = new(noteWords)
	return n, nil
}

// EditParams describes a change to part of a note's body.
type EditParams struct {
	ID NoteID
	// Old is the exact text to replace. Empty means append New to the body.
	Old string
	New string
	// ReplaceAll replaces every occurrence of Old instead of requiring
	// exactly one.
	ReplaceAll bool
	Change
}

// EditNote replaces text in a note's body, or appends to it, without the
// caller resending the rest. It returns ErrNotFound for a missing note and
// a *ValidationError when Old does not match exactly once.
func (s *Service) EditNote(ctx context.Context, nb NotebookID, p EditParams) (Note, error) {
	if p.ID.Reserved() {
		return Note{}, invalid("id", "%q is maintained by the server and is read-only", p.ID)
	}
	if p.Old == "" && p.New == "" {
		return Note{}, invalid("new_text", "is empty and so is old_text; nothing to do")
	}
	if _, err := s.Notebook(ctx, nb); err != nil {
		return Note{}, err
	}
	for attempt := 1; ; attempt++ {
		n, err := s.note(ctx, nb, p.ID)
		if err != nil {
			return Note{}, err
		}
		before := n
		if n.Body, err = applyEdit(n.Body, p); err != nil {
			return Note{}, err
		}
		if len(n.Body) > MaxBodyBytes {
			return Note{}, invalid("new_text", "would grow the note past %d bytes; start a new note", MaxBodyBytes)
		}
		n, err = s.put(ctx, nb, n, &before, Cond{Version: n.Version}, p.Actor)
		if errors.Is(err, ErrConflict) && attempt < writeAttempts {
			continue // the edit is relative, so it is safe to reapply
		}
		if err != nil {
			return Note{}, err
		}
		s.record(ctx, nb, "Update", n, p.Summary, false)
		return n, nil
	}
}

func applyEdit(body string, p EditParams) (string, error) {
	if p.Old == "" {
		if body != "" && !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		return body + p.New, nil
	}
	switch count := strings.Count(body, p.Old); {
	case count == 0:
		return "", invalid("old_text", "does not occur in note %q; read the note and copy the text exactly, including whitespace", p.ID)
	case count > 1 && !p.ReplaceAll:
		return "", invalid("old_text", "occurs %d times in note %q; include more surrounding text to make it unique, or set replace_all", count, p.ID)
	}
	return strings.ReplaceAll(body, p.Old, p.New), nil
}

// DeleteNote removes a note, or returns ErrNotFound.
func (s *Service) DeleteNote(ctx context.Context, nb NotebookID, id NoteID, c Change) error {
	if id.Reserved() {
		return invalid("id", "%q is maintained by the server and cannot be deleted", id)
	}
	if _, err := s.Notebook(ctx, nb); err != nil {
		return err
	}
	n, err := s.note(ctx, nb, id)
	if err != nil {
		return err
	}
	if err := s.archive(ctx, nb, n); err != nil {
		return err
	}
	if err := s.store.Delete(ctx, noteKey(nb, id)); err != nil {
		return fmt.Errorf("delete note %q in notebook %q: %w", id, nb, err)
	}
	s.record(ctx, nb, "Deletion", n, c.Summary, true)
	return nil
}

// ListParams filters and pages a listing.
type ListParams struct {
	Prefix string // only notes whose ID starts with this
	Type   string // only notes of this OKF type, compared case-insensitively
	Tag    string // only notes carrying this tag
	// LinkedTo keeps only notes that link to this note: its backlinks.
	LinkedTo NoteID
	Page
}

// Page selects one page of a result. The zero value is the first page at
// the default size.
type Page struct {
	Limit  int
	Cursor string
}

// ListNotes returns the notes of a notebook sorted by ID, and the cursor of
// the next page, which is empty on the last one.
func (s *Service) ListNotes(ctx context.Context, nb NotebookID, p ListParams) ([]Note, string, error) {
	all, err := s.load(ctx, nb)
	if err != nil {
		return nil, "", err
	}
	tag := strings.ToLower(p.Tag)
	var notes []Note
	for _, n := range all {
		if !strings.HasPrefix(string(n.ID), p.Prefix) || !matches(n, p.Type, tag) {
			continue
		}
		if p.LinkedTo != "" {
			if _, found := slices.BinarySearch(n.links, p.LinkedTo); !found {
				continue
			}
		}
		notes = append(notes, n)
	}
	return paginate(notes, p.Page)
}

// AllNotes returns every note of a notebook from one listing: what an export
// needs, where pages read one after another could repeat or miss a note that
// is created or deleted in between. It is not a snapshot: a note replaced
// while the others are read is returned as it was or as it became.
func (s *Service) AllNotes(ctx context.Context, nb NotebookID) ([]Note, error) {
	return s.load(ctx, nb)
}

func matches(n Note, typ, tag string) bool {
	if typ != "" && !strings.EqualFold(n.Type, typ) {
		return false
	}
	return tag == "" || slices.Contains(n.Tags, tag)
}

const (
	defaultLimit = 20
	maxLimit     = 100
)

// paginate cuts one page out of items. The cursor is the offset of the
// page's first item; callers treat it as opaque.
func paginate[T any](items []T, p Page) ([]T, string, error) {
	offset := 0
	if p.Cursor != "" {
		var err error
		if offset, err = strconv.Atoi(p.Cursor); err != nil || offset < 0 {
			return nil, "", invalid("cursor", "%q is not a cursor returned by this tool; omit it to start from the first page", p.Cursor)
		}
	}
	limit := p.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	offset = min(offset, len(items))
	end := min(offset+limit, len(items))
	next := ""
	if end < len(items) {
		next = strconv.Itoa(end)
	}
	return items[offset:end], next, nil
}

// load returns every note of a notebook, sorted by ID. It lists the bundle
// and fetches only the notes whose version changed since the last call, so
// that listing and search stay cheap on a remote store and still see edits
// made behind the server's back.
func (s *Service) load(ctx context.Context, nb NotebookID) ([]Note, error) {
	if _, err := s.Notebook(ctx, nb); err != nil {
		return nil, err
	}
	prefix := bundleKey(nb)
	objects, err := s.store.List(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("list notes in notebook %q: %w", nb, err)
	}

	s.mu.Lock()
	cached := s.notes[nb]
	s.mu.Unlock()

	// Reuse what is cached and unchanged; note which notes need fetching.
	notes := make([]Note, 0, len(objects))
	var stale []int // indexes into notes
	for _, o := range objects {
		name, ok := strings.CutSuffix(strings.TrimPrefix(o.Key, prefix), ".md")
		if !ok {
			continue
		}
		id, err := ParseNoteID(name)
		if err != nil || id.Reserved() {
			continue // not a concept document
		}
		n, ok := cached[id]
		if !ok || n.Version != o.Version {
			n = Note{ID: id}
			stale = append(stale, len(notes))
		}
		notes = append(notes, n)
	}

	// Fetch the rest a few at a time: on S3 each is a round trip. Every
	// goroutine writes only its own element of notes and errs.
	var (
		wg   sync.WaitGroup
		sem  = make(chan struct{}, loadConcurrency)
		errs = make([]error, len(stale))
	)
	for k, i := range stale {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[k] = ctx.Err()
				return
			}
			notes[i], errs[k] = s.note(ctx, nb, notes[i].ID)
		})
	}
	wg.Wait()

	fresh := make(map[NoteID]Note, len(notes))
	kept := notes[:0]
	next := 0 // position in stale
	for i, n := range notes {
		if next < len(stale) && stale[next] == i {
			err := errs[next]
			next++
			if errors.Is(err, ErrNotFound) {
				continue // deleted since the listing
			}
			if err != nil {
				return nil, err
			}
		}
		fresh[n.ID] = n
		kept = append(kept, n)
	}

	s.mu.Lock()
	s.notes[nb] = fresh
	s.mu.Unlock()
	return kept, nil
}
