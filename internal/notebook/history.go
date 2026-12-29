package notebook

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// MaxRevisions is how many earlier versions of one note are kept. A change
// beyond that deletes the oldest, so history is bounded per note.
const MaxRevisions = 20

// Revision is one earlier version of a note: the content a change replaced.
type Revision struct {
	NoteID  NoteID
	Version string    // the content's version, as note_read reports it
	At      time.Time // when this content was replaced
}

// revisionOf reads a revision out of its stored key. ok is false for a key
// this package did not write.
func revisionOf(nb NotebookID, id NoteID, key string) (Revision, bool) {
	name, ok := strings.CutSuffix(strings.TrimPrefix(key, historyPrefixOf(nb, id)), ".md")
	if !ok {
		return Revision{}, false
	}
	at, version, ok := strings.Cut(name, "-")
	if !ok {
		return Revision{}, false
	}
	when, err := time.Parse(historyTime, at)
	if err != nil {
		return Revision{}, false
	}
	return Revision{NoteID: id, Version: version, At: when}, true
}

// Revisions returns the earlier versions of a note that are still kept,
// newest first. A deleted note keeps its revisions.
func (s *Service) Revisions(ctx context.Context, nb NotebookID, id NoteID) ([]Revision, error) {
	if _, err := s.Notebook(ctx, nb); err != nil {
		return nil, err
	}
	objects, err := s.store.List(ctx, historyPrefixOf(nb, id))
	if err != nil {
		return nil, fmt.Errorf("list revisions of note %q in notebook %q: %w", id, nb, err)
	}
	revs := make([]Revision, 0, len(objects))
	for _, o := range objects {
		if r, ok := revisionOf(nb, id, o.Key); ok {
			revs = append(revs, r)
		}
	}
	slices.SortFunc(revs, func(a, b Revision) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return cmp.Compare(a.Version, b.Version)
	})
	return revs, nil
}

// Revision returns the content a note had at the given version, whether or
// not the note still exists. It returns ErrNotFound when no such revision is
// kept.
func (s *Service) Revision(ctx context.Context, nb NotebookID, id NoteID, version string) (Note, error) {
	revs, err := s.Revisions(ctx, nb, id)
	if err != nil {
		return Note{}, err
	}
	for _, r := range revs {
		if r.Version != version {
			continue
		}
		data, _, err := s.store.Get(ctx, historyKey(nb, id, r.At, r.Version))
		if errors.Is(err, ErrNotFound) {
			continue // trimmed between the listing and the read
		}
		if err != nil {
			return Note{}, fmt.Errorf("read revision %s of note %q in notebook %q: %w", version, id, nb, err)
		}
		return parseNote(id, data, version), nil
	}
	return Note{}, fmt.Errorf("note %q in notebook %q has no revision %q: %w", id, nb, version, ErrNotFound)
}

// archive keeps the content a note had before a change, so the change can be
// undone. A failure to keep it stops the change rather than losing memory;
// trimming old revisions afterwards is housekeeping and only warns.
func (s *Service) archive(ctx context.Context, nb NotebookID, n Note) error {
	if n.Version == "" {
		return nil // nothing was stored yet
	}
	objects, err := s.store.List(ctx, historyPrefixOf(nb, n.ID))
	if err != nil {
		return fmt.Errorf("list revisions before changing note %q in notebook %q: %w", n.ID, nb, err)
	}
	// A change that lost a race and tried again sees the content it already
	// kept. Storing it twice would waste the bound and show the model a
	// revision it cannot tell from its twin.
	for _, o := range objects {
		if r, ok := revisionOf(nb, n.ID, o.Key); ok && r.Version == n.Version {
			return nil
		}
	}
	key := historyKey(nb, n.ID, s.now().UTC(), n.Version)
	if _, err := s.store.Put(ctx, key, n.format(), Cond{Absent: true}); err != nil && !errors.Is(err, ErrConflict) {
		return fmt.Errorf("keep the content note %q had before this change, in notebook %q: %w", n.ID, nb, err)
	}
	if err := s.trimHistory(ctx, append(objects, Object{Key: key})); err != nil {
		s.log.WarnContext(ctx, "trim note history", "notebook", nb, "note", n.ID, "err", err)
	}
	return nil
}

// trimHistory deletes all but the newest MaxRevisions of a note's keys, given
// every object under its history prefix. A key starts with the timestamp of
// the revision it holds, so sorting by key sorts revisions by age.
func (s *Service) trimHistory(ctx context.Context, objects []Object) error {
	slices.SortFunc(objects, func(a, b Object) int { return cmp.Compare(a.Key, b.Key) })
	for _, o := range objects[:max(0, len(objects)-MaxRevisions)] {
		if err := s.store.Delete(ctx, o.Key); err != nil {
			return fmt.Errorf("delete revision %q: %w", o.Key, err)
		}
	}
	return nil
}
