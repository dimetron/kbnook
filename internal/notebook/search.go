package notebook

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Hit is one search result: a note and the passage of its body that matched.
type Hit struct {
	Notebook NotebookID
	Note     Note
	// Score is between 0 and 1: how much of the query the note covers,
	// weighted by how rare each term is in the notebook. 1 is a note whose
	// title is the query.
	Score float64
	// MatchedTerms are the query terms found in the note, as typed. Fewer
	// than the query has means a partial match. The function words of a
	// question ("how do we") are not terms.
	MatchedTerms []string
	// Snippet is body text around the first match, and Start and End are
	// the byte range of that match in Note.Body: a citation the caller can
	// pass to a ranged read. A hit that matched only metadata has an empty
	// range and a snippet taken from the start of the body.
	Snippet    string
	Start, End int

	exactTitle bool
	relevance  float64 // Score, before a title that is the query makes it 1
}

// SearchParams is a full-text query over one notebook.
type SearchParams struct {
	// Query is words and "quoted phrases". Matching is by whole word,
	// ignoring case and common English endings; an identifier also matches
	// by its parts (writeIndex, note_search). English function words are
	// ignored outside quotes. A note is returned when it contains most of
	// the terms or scores at least half of what the best note scores.
	Query string
	Type  string // only notes of this OKF type
	Tag   string // only notes carrying this tag
	Page
}

// MaxSearchNotebooks is how many notebooks one search may cover.
const MaxSearchNotebooks = 8

// Search ranks the notes of a notebook against a query with BM25F and
// returns one page of hits and the cursor of the next page.
func (s *Service) Search(ctx context.Context, nb NotebookID, p SearchParams) ([]Hit, string, error) {
	return s.SearchNotebooks(ctx, []NotebookID{nb}, p)
}

// SearchNotebooks is Search over several notebooks in one call. Each
// notebook is ranked on its own, so a term is rare or common by that
// notebook's notes, and the hits are merged by score, which is between 0
// and 1 in every notebook. Each hit names its notebook.
func (s *Service) SearchNotebooks(ctx context.Context, nbs []NotebookID, p SearchParams) ([]Hit, string, error) {
	terms := contentTerms(queryTerms(p.Query))
	if len(terms) == 0 {
		return nil, "", invalid("query", "has no words to search for")
	}
	nbs = slices.Compact(slices.Sorted(slices.Values(nbs)))
	if len(nbs) == 0 || len(nbs) > MaxSearchNotebooks {
		return nil, "", invalid("notebooks", "names %d notebooks; name between 1 and %d", len(nbs), MaxSearchNotebooks)
	}
	var hits []Hit
	for _, nb := range nbs {
		notes, err := s.load(ctx, nb)
		if err != nil {
			return nil, "", err
		}
		hits = append(hits, find(nb, notes, terms, p)...)
	}
	return paginate(bestFirst(hits, terms), p.Page)
}

// find returns the notes of one notebook that hold any of the terms and pass
// the filters of p, in no particular order.
func find(nb NotebookID, notes []Note, terms []term, p SearchParams) []Hit {
	tag := strings.ToLower(p.Tag)
	hits := rank(notes, terms, exactTitleKey(p.Query))
	hits = slices.DeleteFunc(hits, func(h Hit) bool { return !matches(h.Note, p.Type, tag) })
	for i := range hits {
		hits[i].Notebook = nb
	}
	return hits
}

// bestFirst drops the hits that match too little of the query and puts the rest
// in order, best first.
func bestFirst(hits []Hit, terms []term) []Hit {
	hits = enoughTerms(hits, len(terms))
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return cmp.Or(boolRank(b.exactTitle)-boolRank(a.exactTitle), cmp.Compare(b.Score, a.Score),
			cmp.Compare(a.Notebook, b.Notebook), cmp.Compare(a.Note.ID, b.Note.ID))
	})
	return hits
}

// WeakScore is the score below which the best hit may only share a few words
// with the query instead of answering it. Queries that no note answers nearly
// always stay below it, and so do some that are answered: TestEvalWeak
// measures both (ADR 11).
const WeakScore = 0.5

// Weak reports whether the first page of a search result may not answer the
// query: it is empty, or its best hit scores below WeakScore.
func Weak(firstPage []Hit) bool {
	return len(firstPage) == 0 || firstPage[0].Score < WeakScore
}

// MaxSimilar is how many notes Similar returns.
const MaxSimilar = 3

// Similar returns the notes of the notebook that most resemble n by the
// words of its title and description: those holding at least half of them,
// best first. It is a hint that n may repeat what is already recorded; it
// is lexical, so it misses the same fact told in other words.
func (s *Service) Similar(ctx context.Context, nb NotebookID, n Note) ([]Hit, error) {
	terms := queryTerms(strings.ReplaceAll(n.Title+" "+n.Description, `"`, " "))
	if len(terms) == 0 {
		return nil, nil
	}
	notes, err := s.load(ctx, nb)
	if err != nil {
		return nil, err
	}
	hits := rank(notes, terms, "")
	hits = slices.DeleteFunc(hits, func(h Hit) bool {
		return h.Note.ID == n.ID || 2*len(h.MatchedTerms) < len(terms)
	})
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Note.ID, b.Note.ID))
	})
	for i := range hits {
		hits[i].Notebook = nb
	}
	return hits[:min(len(hits), MaxSimilar)], nil
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// relevantShare is the share of the best hit's score that keeps a hit holding
// only some of the query's terms.
const relevantShare = 0.5

// enoughTerms keeps the hits that match enough of the query: every term of a
// short query, two thirds of a longer one. A hit with fewer terms stays when
// it scores at least relevantShare of the best: a question asked as a sentence
// has incidental words, and a note that happens to hold those must not hide
// the one that answers it (ADR 13).
func enoughTerms(hits []Hit, terms int) []Hit {
	need := terms
	if terms > 2 {
		need = (2*terms + 2) / 3
	}
	var best float64
	for _, h := range hits {
		best = max(best, h.relevance)
	}
	return slices.DeleteFunc(hits, func(h Hit) bool {
		return len(h.MatchedTerms) < need && h.relevance < relevantShare*best
	})
}

// BM25F parameters. A field's weight multiplies the occurrences found in it:
// where a term occurs says more than how often.
const (
	bm25K1 = 1.2
	bm25B  = 0.75

	// A note that others link to is more likely the one wanted. The boost
	// grows with the logarithm of its backlinks up to this share of the score.
	backlinkBoost     = 0.10
	backlinksFullMass = 15
)

const (
	fieldTitle = iota
	fieldTags
	fieldID
	fieldDesc
	fieldBody
	fieldCount
)

var fieldWeights = [fieldCount]float64{fieldTitle: 4, fieldTags: 3, fieldID: 2, fieldDesc: 2, fieldBody: 1}

// rank scores every note against the terms and returns those that contain at
// least one. The statistics BM25 needs (how many notes hold a term, how long
// notes are) are computed here from the notes themselves: there is no index.
func rank(notes []Note, terms []term, titleKey string) []Hit {
	type doc struct {
		tf     []float64 // weighted occurrences of each term
		length float64
		first  [2]int // byte range of the earliest body match
		exact  bool
	}
	var (
		docs      = make([]doc, len(notes))
		df        = make([]float64, len(terms))
		backlinks = make(map[NoteID]int)
		totalLen  float64
	)
	for i, n := range notes {
		for _, to := range n.links {
			backlinks[to]++
		}
		fields := n.fields()
		d := doc{tf: make([]float64, len(terms)), first: [2]int{-1, -1}, exact: titleKey != "" && tokenKey(fields[fieldTitle]) == titleKey}
		for f, toks := range fields {
			d.length += float64(len(toks))
			for t, term := range terms {
				count, start, end := term.occurrences(toks)
				d.tf[t] += fieldWeights[f] * float64(count)
				if f == fieldBody && count > 0 && (d.first[0] < 0 || start < d.first[0]) {
					d.first = [2]int{start, end}
				}
			}
		}
		for t := range terms {
			if d.tf[t] > 0 {
				df[t]++
			}
		}
		totalLen += d.length
		docs[i] = d
	}

	var (
		n       = float64(len(notes))
		avgLen  = max(totalLen/max(n, 1), 1)
		idf     = make([]float64, len(terms))
		maximum float64 // the score of a note saturated with every term
	)
	for t := range terms {
		idf[t] = math.Log((n-df[t]+0.5)/(df[t]+0.5) + 1)
		maximum += idf[t] * (bm25K1 + 1)
	}

	var hits []Hit
	for i, note := range notes {
		d := docs[i]
		h := Hit{Note: note, exactTitle: d.exact}
		norm := 1 - bm25B + bm25B*d.length/avgLen
		for t, term := range terms {
			if d.tf[t] == 0 {
				continue
			}
			h.Score += idf[t] * d.tf[t] * (bm25K1 + 1) / (d.tf[t] + bm25K1*norm)
			h.MatchedTerms = append(h.MatchedTerms, term.text)
		}
		if len(h.MatchedTerms) == 0 {
			continue
		}
		h.Score /= maximum
		h.Score *= 1 + backlinkBoost*min(1, math.Log1p(float64(backlinks[note.ID]))/math.Log1p(backlinksFullMass))
		h.relevance = h.Score
		if d.exact {
			h.Score = 1
		}
		h.Score = math.Round(min(h.Score, 1)*1000) / 1000
		if d.first[0] >= 0 {
			h.Start, h.End = d.first[0], d.first[1]
		}
		h.Snippet = snippet(note.Body, h.Start, h.End)
		hits = append(hits, h)
	}
	return hits
}

// noteWords holds a note's fields split into words, found on first use.
type noteWords struct {
	once   sync.Once
	fields [fieldCount][]token
}

// fields returns the note's searchable fields as words. Splitting is most
// of the cost of a search, so it is done once per version of a note and
// kept with the cached note; a note made without parsing is split anew.
func (n Note) fields() *[fieldCount][]token {
	split := func() [fieldCount][]token {
		return [fieldCount][]token{
			fieldTitle: tokenize(n.Title),
			fieldTags:  tokenize(strings.Join(n.Tags, " ")),
			fieldID:    tokenize(string(n.ID)),
			fieldDesc:  tokenize(n.Description),
			fieldBody:  tokenize(n.Body),
		}
	}
	if n.words == nil {
		f := split()
		return &f
	}
	n.words.once.Do(func() { n.words.fields = split() })
	return &n.words.fields
}

// term is one thing the query asks for: a word, an identifier or a quoted
// phrase, as the sequence of folded words that must occur one after another.
type term struct {
	text  string   // as typed, lowercase
	words []string // folded
	// whole is set when the term is one identifier written in parts
	// (RustFS): it then also matches the same letters written as one word
	// (rustfs).
	whole string
	// function is set for a function word typed outside quotes.
	function bool
}

// functionWords are the English words that hold a sentence together and say
// nothing about its subject: articles, pronouns, prepositions, conjunctions,
// auxiliary verbs and question words. Negations are left out: they do say
// something.
var functionWords = func() map[string]bool {
	words := make(map[string]bool)
	for w := range strings.FieldsSeq(`
		a an the this that these those some any each every such
		i me my we us our you your he him his she her it its they them their one
		who whom whose which what when where why how
		am is are was were be been being do does did doing have has had having
		can could will would shall should may might must
		of in on at by for from to into onto with about as over under between
		through during after before than via per
		and or but if so then because while whether
		there here just also too very really actually
	`) {
		words[w] = true
	}
	return words
}()

// isFunctionWord reports whether a word of a query, as typed, is a function
// word, alone or contracted (what's). One in capitals is not: it is a name
// (IT, WHO), also as a possessive (WHO's).
func isFunctionWord(word string) bool {
	word = strings.TrimFunc(word, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if lower := strings.ToLower(word); strings.HasSuffix(lower, "n't") || strings.HasSuffix(lower, "n’t") {
		return false // can't is not can
	}
	if i := strings.IndexAny(word, "'’"); i > 0 {
		word = word[:i]
	}
	if len(word) > 1 && word == strings.ToUpper(word) {
		return false
	}
	return functionWords[strings.ToLower(word)]
}

// withoutPossessive returns a word of a query without the 's at its end, which
// would make it a phrase that only the same possessive matches: a question
// about Ada's role is about Ada.
func withoutPossessive(word string) string {
	trimmed := strings.TrimRightFunc(word, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, ending := range []string{"'s", "’s", "'S", "’S"} {
		if base, ok := strings.CutSuffix(trimmed, ending); ok {
			return base
		}
	}
	return word
}

// contentTerms returns the terms that say what a query is about: all but its
// function words, or all of them when it has nothing else.
func contentTerms(terms []term) []term {
	var content []term
	for _, t := range terms {
		if !t.function {
			content = append(content, t)
		}
	}
	if len(content) == 0 {
		return terms
	}
	return content
}

// queryTerms splits a query into terms, keeping quoted phrases whole and
// marking function words.
func queryTerms(q string) []term {
	var terms []term
	add := func(text, words string, function bool) {
		toks := tokenize(words)
		if len(toks) == 0 {
			return
		}
		t := term{text: strings.ToLower(text), function: function}
		for _, tok := range toks {
			t.words = append(t.words, tok.text)
		}
		if toks[0].wholeEnd == toks[len(toks)-1].end {
			t.whole = toks[0].whole
		}
		i := slices.IndexFunc(terms, func(other term) bool { return slices.Equal(other.words, t.words) })
		if i < 0 {
			terms = append(terms, t)
			return
		}
		// Named once, in capitals or quotes, it is a name throughout.
		terms[i].function = terms[i].function && function
	}
	for i, part := range strings.Split(q, `"`) {
		if i%2 == 1 { // inside quotes
			phrase := strings.Join(strings.Fields(part), " ")
			add(phrase, phrase, false)
			continue
		}
		for _, word := range strings.Fields(part) {
			add(word, withoutPossessive(word), isFunctionWord(word))
		}
	}
	return terms
}

// occurrences counts where the term occurs in toks and returns the byte
// range of the first place.
func (t term) occurrences(toks []token) (count, start, end int) {
	found := func(from, to int) {
		if count == 0 {
			start, end = from, to
		}
		count++
	}
	for i, tok := range toks {
		switch {
		case t.whole != "" && tok.text == t.whole:
			found(tok.start, tok.end)
		case len(t.words) == 1 && tok.whole == t.words[0]:
			found(tok.start, tok.wholeEnd)
		case i+len(t.words) <= len(toks) && tok.text == t.words[0]:
			last := i + len(t.words) - 1
			if slices.EqualFunc(toks[i:last+1], t.words, func(tok token, w string) bool { return tok.text == w }) {
				found(tok.start, toks[last].end)
			}
		}
	}
	return count, start, end
}

// exactTitleKey is the query as a title would have to read to equal it.
func exactTitleKey(q string) string {
	return tokenKey(tokenize(strings.ReplaceAll(q, `"`, " ")))
}

func tokenKey(toks []token) string {
	words := make([]string, len(toks))
	for i, tok := range toks {
		words[i] = tok.text
	}
	return strings.Join(words, " ")
}

// token is one word of a text, lowercased and folded, with the byte range
// it came from. An identifier written in parts yields one token per part;
// the first also carries the identifier as one word, and where that ends.
type token struct {
	text       string
	start, end int
	whole      string
	wholeEnd   int
}

// tokenize splits s into words at anything that is not a letter or a digit,
// and identifiers at the capital letters inside them, so that note_search,
// writeIndex and HTTPServer are found by "search", "index" and "server".
func tokenize(s string) []token {
	var toks []token
	word := func(from, to int) {
		first := len(toks)
		part := from
		runes := []rune(s[from:to])
		at := from
		for i, r := range runes {
			if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]) && unicode.IsUpper(runes[i-1]))) {
				toks = append(toks, token{text: fold(strings.ToLower(s[part:at])), start: part, end: at})
				part = at
			}
			at += utf8.RuneLen(r)
		}
		toks = append(toks, token{text: fold(strings.ToLower(s[part:to])), start: part, end: to})
		toks[first].wholeEnd = to
		if len(toks)-first > 1 {
			toks[first].whole = fold(strings.ToLower(s[from:to]))
		}
	}
	start := -1
	for i, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			word(start, i)
			start = -1
		}
	}
	if start >= 0 {
		word(start, len(s))
	}
	return toks
}

// fold removes the common English endings of a lowercase word, so that a
// query for "retry" finds "retries" and "deployed" finds "deploying". It is
// deliberately small: it conflates a few unrelated words and misses
// irregular forms, and words in other languages pass through unchanged.
func fold(w string) string {
	n := len(w)
	switch {
	case n > 4 && (strings.HasSuffix(w, "ies") || strings.HasSuffix(w, "ied")):
		return w[:n-3] + "y"
	case n > 4 && hasSuffix(w, "sses", "xes", "ches", "shes", "zzes"):
		w = w[:n-2]
	case n > 3 && strings.HasSuffix(w, "s") && !hasSuffix(w, "ss", "us", "is"):
		w = w[:n-1]
	case n > 5 && strings.HasSuffix(w, "ing") && strings.ContainsAny(w[:n-3], "aeiouy"):
		w = undouble(w[:n-3])
	case n > 4 && strings.HasSuffix(w, "ed") && !strings.HasSuffix(w, "eed") && strings.ContainsAny(w[:n-2], "aeiouy"):
		w = undouble(w[:n-2])
	}
	if len(w) > 4 && strings.HasSuffix(w, "e") {
		w = w[:len(w)-1]
	}
	return w
}

func hasSuffix(w string, suffixes ...string) bool {
	return slices.ContainsFunc(suffixes, func(s string) bool { return strings.HasSuffix(w, s) })
}

// undouble undoes the doubled consonant of "running" and "stopped".
func undouble(w string) string {
	if n := len(w); n > 2 && w[n-1] == w[n-2] && strings.IndexByte("bgmnprt", w[n-1]) >= 0 {
		return w[:n-1]
	}
	return w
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
