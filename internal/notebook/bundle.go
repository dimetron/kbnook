package notebook

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// OKFVersion is the Open Knowledge Format version the bundles conform to.
const OKFVersion = "0.2"

// Reserved OKF files at the root of every bundle.
const (
	indexID NoteID = "index"
	logID   NoteID = "log"
)

// record does the bookkeeping that follows a change to a note: an entry in
// the bundle's log.md and, when the set of notes or their titles changed, a
// regenerated index.md. Both files are derived from the notes, so a failure
// here is logged and absorbed instead of failing a write that already
// happened; the next change repairs the index.
func (s *Service) record(ctx context.Context, nb NotebookID, verb string, n Note, summary string, reindex bool) {
	if err := s.appendLog(ctx, nb, logEntry(verb, n, summary)); err != nil {
		s.log.WarnContext(ctx, "update log.md", "notebook", nb, "note", n.ID, "err", err)
	}
	if !reindex {
		return
	}
	if err := s.writeIndex(ctx, nb); err != nil {
		s.log.WarnContext(ctx, "update index.md", "notebook", nb, "err", err)
	}
}

func logEntry(verb string, n Note, summary string) string {
	entry := fmt.Sprintf("* **%s**: [%s](%s)", verb, linkText(n.Title), n.ID.Link())
	if summary = oneLine(summary); summary != "" {
		entry += " - " + summary
	}
	if n.GeneratedBy != "" {
		entry += " (" + n.GeneratedBy + ")"
	}
	return entry
}

// appendLog adds an entry to log.md under today's heading, newest first.
func (s *Service) appendLog(ctx context.Context, nb NotebookID, entry string) error {
	key := noteKey(nb, logID)
	heading := "## " + s.now().UTC().Format("2006-01-02")
	for attempt := 1; ; attempt++ {
		data, version, err := s.store.Get(ctx, key)
		cond := Cond{Version: version}
		if errors.Is(err, ErrNotFound) {
			title := string(nb)
			if meta, err := s.Notebook(ctx, nb); err == nil {
				title = meta.Title
			}
			data, cond = []byte("# "+title+" Update Log\n"), Cond{Absent: true}
		} else if err != nil {
			return err
		}
		_, err = s.store.Put(ctx, key, []byte(insertLogEntry(string(data), heading, entry)), cond)
		if errors.Is(err, ErrConflict) && attempt < bookkeepingAttempts && s.backOff(ctx, attempt) {
			continue
		}
		return err
	}
}

// bookkeepingAttempts bounds the retries of a log or index write. Every
// writer of a notebook meets every other at these two files, so they get
// more attempts than a note does, spaced out so the writers stop colliding.
const bookkeepingAttempts = 12

// backOff waits a short random time that grows with the attempt. It
// reports false if ctx ended first.
func (s *Service) backOff(ctx context.Context, attempt int) bool {
	wait := time.Duration(attempt) * time.Duration(5+rand.IntN(20)) * time.Millisecond
	select {
	case <-time.After(wait):
		return true
	case <-ctx.Done():
		return false
	}
}

// insertLogEntry places entry first under heading, adding the heading above
// all older dates if the log does not have it yet.
func insertLogEntry(log, heading, entry string) string {
	if before, after, ok := strings.Cut(log, heading+"\n"); ok {
		return before + heading + "\n" + entry + "\n" + after
	}
	title, rest, _ := strings.Cut(log, "\n")
	rest = strings.TrimLeft(rest, "\n")
	out := title + "\n\n" + heading + "\n" + entry + "\n"
	if rest != "" {
		out += "\n" + rest
	}
	return out
}

// writeIndex regenerates the bundle's root index.md from its notes.
func (s *Service) writeIndex(ctx context.Context, nb NotebookID) error {
	meta, err := s.Notebook(ctx, nb)
	if err != nil {
		return err
	}
	key := noteKey(nb, indexID)
	for attempt := 1; ; attempt++ {
		// The index's version is read before the notes are. If another
		// writer replaces the index in between, this write is refused and
		// retried with a fresh view, so an index made from an older set of
		// notes can never overwrite one made from a newer set.
		_, version, err := s.store.Get(ctx, key)
		cond := Cond{Version: version}
		if errors.Is(err, ErrNotFound) {
			cond = Cond{Absent: true}
		} else if err != nil {
			return err
		}
		notes, err := s.load(ctx, nb)
		if err != nil {
			return err
		}
		_, err = s.store.Put(ctx, key, []byte(formatIndex(meta, notes)), cond)
		if errors.Is(err, ErrConflict) && attempt < bookkeepingAttempts && s.backOff(ctx, attempt) {
			continue
		}
		return err
	}
}

// formatIndex renders an OKF index: one section for the notes at the bundle
// root and one per top-level directory, each a list of links with the
// notes' descriptions. notes must be sorted by ID.
func formatIndex(nb Notebook, notes []Note) string {
	var b strings.Builder
	b.WriteString("---\nokf_version: \"" + OKFVersion + "\"\n---\n\n")

	section := func(heading string, in func(Note) bool) {
		wrote := false
		for _, n := range notes {
			if !in(n) {
				continue
			}
			if !wrote {
				b.WriteString("# " + heading + "\n\n")
				wrote = true
			}
			b.WriteString("* [" + linkText(n.Title) + "](" + string(n.ID) + ".md)")
			if d := oneLine(n.Description); d != "" {
				b.WriteString(" - " + d)
			}
			b.WriteString("\n")
		}
		if wrote {
			b.WriteString("\n")
		}
	}

	dirOf := func(n Note) string {
		dir, _, nested := strings.Cut(string(n.ID), "/")
		if !nested {
			return ""
		}
		return dir
	}
	section(oneLine(nb.Title), func(n Note) bool { return dirOf(n) == "" })
	seen := map[string]bool{"": true}
	for _, n := range notes {
		dir := dirOf(n)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		section(dir, func(n Note) bool { return dirOf(n) == dir })
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// oneLine collapses s onto a single line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// linkText makes s safe as the text of a markdown link.
func linkText(s string) string {
	return strings.NewReplacer("[", "(", "]", ")").Replace(oneLine(s))
}
