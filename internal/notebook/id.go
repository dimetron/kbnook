package notebook

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

// ValidationError reports an argument the domain rejected. Field names the
// argument as the caller knows it.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Reason }

func invalid(field, format string, args ...any) error {
	return &ValidationError{Field: field, Reason: fmt.Sprintf(format, args...)}
}

// NotebookID names a notebook. It is also the notebook's directory name.
type NotebookID string

// NoteID names a note inside a notebook: a slash-separated path such as
// "people/ada" or "adr/0001-use-okf".
type NoteID string

var segment = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

const (
	maxNotebookIDLen = 64
	maxNoteIDLen     = 200
	maxNoteDepth     = 8
)

// ParseNotebookID validates s as a notebook ID: lowercase letters, digits,
// '.', '_' and '-', starting with a letter or digit, at most 64 bytes.
func ParseNotebookID(s string) (NotebookID, error) {
	if s == "" {
		return "", invalid("notebook", "is empty")
	}
	if len(s) > maxNotebookIDLen || !segment.MatchString(s) {
		return "", invalid("notebook", "%q is not a valid ID; use lowercase letters, digits, '-', '_' or '.', starting with a letter or digit, at most %d characters", s, maxNotebookIDLen)
	}
	return NotebookID(s), nil
}

// ParseNoteID validates s as a note ID. It accepts the forms a caller is
// likely to copy from a link ("/people/ada.md") and returns the canonical
// one ("people/ada").
func ParseNoteID(s string) (NoteID, error) {
	orig := s
	s = strings.TrimSuffix(strings.TrimPrefix(s, "/"), ".md")
	if s == "" {
		return "", invalid("id", "is empty")
	}
	if len(s) > maxNoteIDLen {
		return "", invalid("id", "is longer than %d characters", maxNoteIDLen)
	}
	if strings.Count(s, "/") >= maxNoteDepth {
		return "", invalid("id", "is nested deeper than %d levels", maxNoteDepth)
	}
	for seg := range strings.SplitSeq(s, "/") {
		if !segment.MatchString(seg) {
			return "", invalid("id", "%q is not a valid note ID; use slash-separated segments of lowercase letters, digits, '-', '_' or '.', for example \"projects/kbnook\"", orig)
		}
	}
	return NoteID(s), nil
}

// Reserved reports whether the ID names an OKF index or log file, which the
// server maintains and callers may only read.
func (id NoteID) Reserved() bool {
	base := path.Base(string(id))
	return base == "index" || base == "log"
}

// Link returns the bundle-relative markdown link target of the note.
func (id NoteID) Link() string { return "/" + string(id) + ".md" }

// Storage keys. Notebook metadata sits beside the bundles so that a bundle
// directory holds nothing but OKF files.
const (
	notebookPrefix = "notebooks/"
	bundlePrefix   = "bundles/"
	// historyPrefix sits beside the bundles for the same reason: a replaced
	// note is not part of today's notebook, and the bundle stays plain OKF.
	historyPrefix = "history/"
)

func notebookKey(nb NotebookID) string { return notebookPrefix + string(nb) + ".json" }
func bundleKey(nb NotebookID) string   { return bundlePrefix + string(nb) + "/" }

// historyKey is where the content a note had before a change is kept:
// under the note's own ID, named by the time it was replaced and the version
// that content had. The timestamp sorts the revisions by age, so it keeps
// sub-second precision: two changes in the same second must still order.
func historyKey(nb NotebookID, id NoteID, at time.Time, version string) string {
	return historyPrefix + string(nb) + "/" + string(id) + "/" + at.UTC().Format(historyTime) + "-" + version + ".md"
}

// historyTime is the sortable form of a revision's timestamp in its key. It
// keeps nanoseconds, which sort as fixed-width digits, and holds no character
// a filesystem rejects.
const historyTime = "20060102T150405.000000000Z"

// historyPrefixOf is the key prefix of one note's revisions.
func historyPrefixOf(nb NotebookID, id NoteID) string {
	return historyPrefix + string(nb) + "/" + string(id) + "/"
}

// adrNumberKey is where an ADR number is claimed before the ADR is written.
// It lies outside the bundle, which holds only OKF documents.
func adrNumberKey(nb NotebookID, number int) string {
	return fmt.Sprintf("claims/%s/adr/%04d", nb, number)
}

func noteKey(nb NotebookID, id NoteID) string {
	return bundleKey(nb) + string(id) + ".md"
}
