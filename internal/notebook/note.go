package notebook

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DefaultType is the OKF type given to a note written without one.
const DefaultType = "Note"

// Status is the OKF lifecycle state of a note.
type Status string

// The OKF lifecycle states. A note without a status is stable.
const (
	StatusDraft      Status = "draft"
	StatusStable     Status = "stable"
	StatusDeprecated Status = "deprecated"
)

// ParseStatus validates s as an OKF status. The empty string is valid and
// means "unset".
func ParseStatus(s string) (Status, error) {
	switch st := Status(s); st {
	case "", StatusDraft, StatusStable, StatusDeprecated:
		return st, nil
	}
	return "", invalid("status", "%q is not one of draft, stable, deprecated", s)
}

// Note is one OKF concept document.
type Note struct {
	ID          NoteID
	Type        string
	Title       string
	Description string
	Tags        []string
	Status      Status // empty means stable
	// GeneratedBy is the OKF actor that last changed the content, and
	// Updated is when.
	GeneratedBy string
	Updated     time.Time
	// StaleAfter is the instant from which the content should no longer
	// be trusted without checking. The zero value means it does not expire.
	StaleAfter time.Time
	Body       string
	// Version identifies this exact stored content; pass it back to make a
	// write conditional on nobody else having changed the note.
	Version string

	// extra holds the frontmatter this package does not interpret, in
	// document order, so that it survives a rewrite.
	extra []field
	// malformed reports that the document opened frontmatter and never
	// closed it, which parseNote reads as a note whose body is the whole
	// file. A check reports it; nothing else changes behaviour on it.
	malformed bool
	// links caches extractLinks for the stored content. It is set when a
	// note is parsed from, or written to, the store.
	links []NoteID
	// words caches the note's text split into words for search. Like
	// links it is made afresh when a note is parsed or written; copies of a
	// note share it, so the words are found once per version. A copy whose
	// title, tags, description, body or ID is changed must get a new one (put
	// does), or search would read the old words.
	words *noteWords
}

// Extra returns the note's uninterpreted frontmatter as key to source text,
// for example "sources" or "adr_status".
func (n Note) Extra() map[string]string {
	m := make(map[string]string, len(n.extra))
	for _, f := range n.extra {
		_, v, _ := strings.Cut(f.raw, ":")
		m[f.key] = strings.TrimSpace(v)
	}
	return m
}

// extraScalar returns the value of an uninterpreted scalar key, or "".
func (n Note) extraScalar(key string) string {
	for _, f := range n.extra {
		if f.key == key {
			return f.scalar()
		}
	}
	return ""
}

// setExtra sets an uninterpreted key to an already-encoded YAML value,
// replacing the key if present. It copies the slice: notes are values.
func (n *Note) setExtra(key, yaml string) {
	f := field{key: key, raw: key + ": " + yaml}
	extra := slices.Clone(n.extra)
	if i := slices.IndexFunc(extra, func(f field) bool { return f.key == key }); i >= 0 {
		extra[i] = f
	} else {
		extra = append(extra, f)
	}
	n.extra = extra
}

// parseNote decodes a stored document. It never fails: a document without
// frontmatter, as a human might drop into the bundle, becomes a note whose
// body is the whole file.
func parseNote(id NoteID, data []byte, version string) Note {
	doc := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data))
	fields, body, ok := splitFrontmatter(doc)
	n := Note{ID: id, Body: body, Version: version}
	// A document that opens frontmatter and never closes it is read as a
	// note whose body is the whole file, which is what a human dropping
	// markdown into a bundle expects. It is still worth reporting.
	n.malformed = !ok && strings.HasPrefix(doc, "---\n")
	for _, f := range fields {
		switch f.key {
		case "type":
			n.Type = f.scalar()
		case "title":
			n.Title = f.scalar()
		case "description":
			n.Description = f.scalar()
		case "tags":
			n.Tags = f.list()
		case "status":
			n.Status = Status(f.scalar())
		case "generated":
			m := f.mapping()
			n.GeneratedBy = m["by"]
			n.Updated = parseTime(m["at"])
		case "stale_after":
			n.StaleAfter = parseTime(f.scalar())
		default:
			n.extra = append(n.extra, f)
		}
	}
	if n.Type == "" {
		n.Type = DefaultType
	}
	if n.Title == "" {
		n.Title = deriveTitle(id, body)
	}
	n.links = extractLinks(n)
	n.words = new(noteWords)
	return n
}

// parseTime reads an OKF timestamp, also accepting a bare date. It returns
// the zero time for anything else.
func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339, time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// Stale reports whether the note is past its StaleAfter instant at now.
func (n Note) Stale(now time.Time) bool {
	return !n.StaleAfter.IsZero() && !now.Before(n.StaleAfter)
}

var relativeTime = regexp.MustCompile(`^(\d{1,5})([hdw])$`)

// ParseStaleAfter reads when a note goes stale: an RFC 3339 time, a date,
// or a span from now such as "12h", "30d" or "2w". "never" yields the zero
// time, which clears an expiry.
func ParseStaleAfter(s string, now time.Time) (time.Time, error) {
	if s == "never" {
		return time.Time{}, nil
	}
	if m := relativeTime.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1]) // the pattern guarantees digits
		unit := map[string]time.Duration{"h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour}[m[2]]
		return now.Add(time.Duration(n) * unit).UTC().Truncate(time.Second), nil
	}
	if t := parseTime(s); !t.IsZero() {
		return t, nil
	}
	return time.Time{}, invalid("stale_after", "%q is not a time; use a span from now such as 30d, 12h or 2w, a date such as 2027-01-31, an RFC 3339 time, or never", s)
}

// deriveTitle picks a display title for a note that has none: its first
// markdown heading, or else its file name.
func deriveTitle(id NoteID, body string) string {
	for line := range strings.Lines(body) {
		if h := strings.TrimLeft(line, "#"); h != line && strings.HasPrefix(h, " ") {
			return strings.TrimSpace(h)
		}
	}
	return path.Base(string(id))
}

// format encodes the note as an OKF concept document.
func (n Note) format() []byte {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("type: " + quote(n.Type) + "\n")
	b.WriteString("title: " + quote(n.Title) + "\n")
	if n.Description != "" {
		b.WriteString("description: " + quote(n.Description) + "\n")
	}
	if len(n.Tags) > 0 {
		b.WriteString("tags: " + quoteList(n.Tags) + "\n")
	}
	if n.Status != "" {
		b.WriteString("status: " + string(n.Status) + "\n")
	}
	if n.GeneratedBy != "" {
		b.WriteString("generated: { by: " + quote(n.GeneratedBy) + ", at: " + n.Updated.UTC().Format(time.RFC3339) + " }\n")
	}
	if !n.StaleAfter.IsZero() {
		b.WriteString("stale_after: " + n.StaleAfter.UTC().Format(time.RFC3339) + "\n")
	}
	for _, f := range n.extra {
		b.WriteString(f.raw + "\n")
	}
	b.WriteString("---\n\n")
	b.WriteString(n.Body)
	if !strings.HasSuffix(n.Body, "\n") {
		b.WriteString("\n")
	}
	return []byte(b.String())
}

// normalizeTags lowercases, trims, de-duplicates and sorts tags.
func normalizeTags(tags []string) ([]string, error) {
	var out []string
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		if strings.ContainsAny(t, ",[]{}\n\"'#:") {
			return nil, invalid("tags", "tag %q contains punctuation; use short plain words", t)
		}
		out = append(out, t)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}
