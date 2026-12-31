package notebook

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Link is one edge of a notebook's graph, seen from one end: the note at the
// other end. OKF links are untyped; what the relationship means is in the
// prose around the link.
type Link struct {
	ID    NoteID
	Title string // empty when Missing
	// Missing reports that no note with this ID exists. OKF allows such
	// links: they may name knowledge that is not written yet.
	Missing bool
}

var (
	// Code is not prose: a link inside it is an example, not a relationship.
	fencedCode = regexp.MustCompile("(?ms)^[ \t]*(?:```|~~~).*?^[ \t]*(?:```|~~~)[ \t]*$")
	codeSpan   = regexp.MustCompile("`[^`\n]*`")
	// The target of an inline markdown link, with optional <> and title.
	linkTarget = regexp.MustCompile(`\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	urlScheme  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
)

// extractLinks returns the IDs of the notes n points at, sorted and without
// duplicates: the markdown links in its body, and the links an ADR keeps in
// its frontmatter. Links out of the bundle, to non-notes and to n itself are
// not part of the graph.
func extractLinks(n Note) []NoteID {
	var ids []NoteID
	add := func(target string) {
		if id, ok := ResolveLink(n.ID, target); ok && id != n.ID {
			ids = append(ids, id)
		}
	}
	prose := codeSpan.ReplaceAllString(fencedCode.ReplaceAllString(n.Body, ""), "")
	for _, m := range linkTarget.FindAllStringSubmatch(prose, -1) {
		add(m[1])
	}
	for _, f := range n.extra {
		if f.key == "supersedes" || f.key == "superseded_by" {
			for _, target := range f.list() {
				add(target)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// ResolveLink turns a link target found in note from into the ID of the note
// it names. A target starting with "/" is relative to the bundle root, any
// other to the directory of from, as OKF specifies. It reports false for
// links that leave the bundle, for anchors and other files, and for the
// bundle's reserved index and log, which are not concept documents. The
// report and the link graph share it so that both see the same edges.
func ResolveLink(from NoteID, target string) (NoteID, bool) {
	if urlScheme.MatchString(target) || strings.HasPrefix(target, "//") {
		return "", false // an external URL
	}
	target, _, _ = strings.Cut(target, "#")
	target, _, _ = strings.Cut(target, "?")
	if !strings.HasSuffix(target, ".md") {
		return "", false // an anchor, a directory or another kind of file
	}
	if rooted, ok := strings.CutPrefix(target, "/"); ok {
		target = rooted
	} else {
		target = path.Join(path.Dir(string(from)), target)
	}
	target = path.Clean(target)
	id, err := ParseNoteID(target)
	if err != nil || id.Reserved() {
		return "", false // outside the bundle, or its index or log
	}
	return id, true
}

// Links returns the notes this note links to.
func (n Note) Links() []NoteID { return n.links }

// Graph returns both ends of a note's links within its notebook: the notes
// it points at, flagged Missing where they do not exist, and the notes that
// point at it. Both are sorted by ID.
func (s *Service) Graph(ctx context.Context, nb NotebookID, n Note) (out, in []Link, err error) {
	notes, err := s.load(ctx, nb)
	if err != nil {
		return nil, nil, err
	}
	titles := make(map[NoteID]string, len(notes))
	for _, other := range notes {
		titles[other.ID] = other.Title
		if _, found := slices.BinarySearch(other.links, n.ID); found {
			in = append(in, Link{ID: other.ID, Title: other.Title})
		}
	}
	for _, id := range n.links {
		title, exists := titles[id]
		out = append(out, Link{ID: id, Title: title, Missing: !exists})
	}
	return out, in, nil
}
