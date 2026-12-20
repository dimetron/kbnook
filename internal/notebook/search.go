package notebook

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"
)

// Hit is one search result: a note and the passage of its body that matched.
type Hit struct {
	Note  Note
	Score int
	// Snippet is body text around the first match, and Start and End are
	// the byte range of that match in Note.Body: a citation the caller can
	// pass to a ranged read. A hit that matched only metadata has an empty
	// range and a snippet taken from the start of the body.
	Snippet    string
	Start, End int
}

// SearchParams is a full-text query over one notebook.
type SearchParams struct {
	// Query is words and "quoted phrases". Matching ignores case and finds
	// a term anywhere inside a word. A note matches if any term occurs;
	// notes matching more terms rank first.
	Query string
	Type  string // only notes of this OKF type
	Tag   string // only notes carrying this tag
	Page
}

// Search ranks the notes of a notebook against a query and returns one page
// of hits and the cursor of the next page.
func (s *Service) Search(ctx context.Context, nb NotebookID, p SearchParams) ([]Hit, string, error) {
	terms := queryTerms(p.Query)
	if len(terms) == 0 {
		return nil, "", invalid("query", "has no words to search for")
	}
	notes, err := s.load(ctx, nb)
	if err != nil {
		return nil, "", err
	}
	tag := strings.ToLower(p.Tag)
	var hits []Hit
	for _, n := range notes {
		if !matches(n, p.Type, tag) {
			continue
		}
		if h, ok := score(n, terms); ok {
			hits = append(hits, h)
		}
	}
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Note.ID, b.Note.ID))
	})
	return paginate(hits, p.Page)
}

// queryTerms splits a query into lowercase terms, keeping quoted phrases whole.
func queryTerms(q string) []string {
	var terms []string
	for i, part := range strings.Split(strings.ToLower(q), `"`) {
		if i%2 == 1 { // inside quotes
			if phrase := strings.Join(strings.Fields(part), " "); phrase != "" {
				terms = append(terms, phrase)
			}
			continue
		}
		terms = append(terms, strings.Fields(part)...)
	}
	slices.Sort(terms)
	return slices.Compact(terms)
}

// Field weights: where a term occurs says more than how often.
const (
	weightTitle = 8
	weightTag   = 6
	weightID    = 4
	weightDesc  = 3
	maxBodyHits = 10    // a long note must not win on repetition alone
	weightTerm  = 1_000 // every additional matching term outranks any field weight
)

func score(n Note, terms []string) (Hit, bool) {
	var (
		title = strings.ToLower(n.Title)
		desc  = strings.ToLower(n.Description)
		id    = string(n.ID)
		body  = strings.ToLower(n.Body)
	)
	h := Hit{Note: n, Start: -1}
	for _, t := range terms {
		pts := weightTitle*strings.Count(title, t) + weightID*strings.Count(id, t) + weightDesc*strings.Count(desc, t)
		if slices.Contains(n.Tags, t) {
			pts += weightTag
		}
		if at := strings.Index(body, t); at >= 0 {
			pts += min(strings.Count(body, t), maxBodyHits)
			if h.Start < 0 || at < h.Start {
				h.Start, h.End = at, at+len(t)
			}
		}
		if pts > 0 {
			h.Score += weightTerm + pts
		}
	}
	if h.Score == 0 {
		return Hit{}, false
	}
	// Lowercasing can change a string's byte length (a few non-ASCII
	// letters do); then offsets into the lowered body do not address the
	// original, and the hit carries no range.
	if h.Start < 0 || len(body) != len(n.Body) {
		h.Start, h.End = 0, 0
	}
	h.Snippet = snippet(n.Body, h.Start, h.End)
	return h, true
}

const (
	snippetBefore = 80
	snippetAfter  = 200
)

// snippet returns the text around body[start:end] on one line, cut at rune
// boundaries, with "…" marking each side that was cut.
func snippet(body string, start, end int) string {
	from := max(start-snippetBefore, 0)
	for from > 0 && !utf8.RuneStart(body[from]) {
		from--
	}
	to := min(end+snippetAfter, len(body))
	for to < len(body) && !utf8.RuneStart(body[to]) {
		to++
	}
	text := oneLine(body[from:to])
	if from > 0 {
		text = "…" + text
	}
	if to < len(body) {
		text += "…"
	}
	return text
}
