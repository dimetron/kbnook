package notebook

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestParseNoteReadsOKFFrontmatter(t *testing.T) {
	doc := `---
type: BigQuery Table
title: "Incident response: data freshness"
description: >
  One row per order,
  across all channels.
tags:
  - sales
  - 'it''s'
status: draft   # not reviewed
generated: { by: reference_agent/gemini-2.5-pro, at: 2026-05-28T14:30:00Z }
# a comment
sources:
  - id: ga4
    resource: https://example.com/schema
verified: { by: human:ada, at: 2026-06-25T09:00:00Z }
---

# Schema

body
`
	n := parseNote("tables/orders", []byte(doc), "v1")

	if n.Type != "BigQuery Table" {
		t.Errorf("Type = %q", n.Type)
	}
	if n.Title != "Incident response: data freshness" {
		t.Errorf("Title = %q", n.Title)
	}
	if n.Description != "One row per order, across all channels." {
		t.Errorf("Description = %q", n.Description)
	}
	if want := []string{"sales", "it's"}; !slices.Equal(n.Tags, want) {
		t.Errorf("Tags = %q, want %q", n.Tags, want)
	}
	if n.Status != StatusDraft {
		t.Errorf("Status = %q, want draft", n.Status)
	}
	if n.GeneratedBy != "reference_agent/gemini-2.5-pro" || !n.Updated.Equal(time.Date(2026, 5, 28, 14, 30, 0, 0, time.UTC)) {
		t.Errorf("generated = %q at %v", n.GeneratedBy, n.Updated)
	}
	if n.Body != "# Schema\n\nbody\n" {
		t.Errorf("Body = %q", n.Body)
	}
	extra := n.Extra()
	if !strings.Contains(extra["sources"], "resource: https://example.com/schema") || extra["verified"] == "" {
		t.Errorf("Extra = %q, want sources and verified preserved", extra)
	}
}

func TestFormatPreservesUnknownFrontmatterVerbatim(t *testing.T) {
	const unknown = "sources:\n  - id: ga4\n    resource: https://example.com/schema\nverified: { by: human:ada, at: 2026-06-25T09:00:00Z }\n"
	doc := "---\ntype: Metric\ntitle: Revenue\n" + unknown + "---\n\nbody\n"

	n := parseNote("metrics/revenue", []byte(doc), "")
	n.Title = "Revenue, recognized"
	out := string(n.format())

	if !strings.Contains(out, unknown) {
		t.Errorf("rewritten note lost unknown frontmatter:\n%s", out)
	}
	if again := parseNote("metrics/revenue", []byte(out), ""); again.Title != "Revenue, recognized" || again.Body != "body\n" {
		t.Errorf("round trip: title %q body %q", again.Title, again.Body)
	}
}

func TestParseNoteWithoutFrontmatter(t *testing.T) {
	tests := []struct {
		name, doc, wantTitle string
	}{
		{"plain markdown", "# Hello there\n\ntext\n", "Hello there"},
		{"no heading", "just text\n", "plain"},
		{"unterminated frontmatter", "---\ntype: X\nno end\n", "plain"},
		{"empty", "", "plain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := parseNote("dir/plain", []byte(tt.doc), "")
			if n.Type != DefaultType || n.Title != tt.wantTitle || n.Body != tt.doc {
				t.Errorf("parseNote(%q) = type %q title %q body %q; want type %q title %q and the whole document as body",
					tt.doc, n.Type, n.Title, n.Body, DefaultType, tt.wantTitle)
			}
		})
	}
}

func TestScalarRoundTrip(t *testing.T) {
	values := []string{
		"plain words",
		"with: colon",
		"trailing space ",
		"true",
		"42",
		`quotes " and ' inside`,
		"hash # sign",
		"línea única",
		"multi\nline",
		"[brackets], {braces}",
		"- dash first",
	}
	for _, v := range values {
		n := Note{ID: "x", Type: v, Title: v, Description: v, Tags: []string{v}, GeneratedBy: v, Body: "b\n"}
		got := parseNote("x", n.format(), "")
		if got.Type != v || got.Title != v || got.Description != v || got.GeneratedBy != v || !slices.Equal(got.Tags, []string{v}) {
			t.Errorf("value %q did not survive a round trip: type %q title %q description %q by %q tags %q\n%s",
				v, got.Type, got.Title, got.Description, got.GeneratedBy, got.Tags, n.format())
		}
	}
}

// FuzzParseNote checks that any input parses without panicking and that a
// parsed note is stable under format and reparse.
func FuzzParseNote(f *testing.F) {
	f.Add("---\ntype: Note\ntitle: T\ntags: [a, b]\n---\n\nbody\n")
	f.Add("---\ntags:\n- a\n- b\ngenerated: { by: x, at: 2026-01-01T00:00:00Z }\n---\nbody")
	f.Add("# no frontmatter\n")
	f.Add("---\n---\n")
	f.Add("---\ntitle: \"unterminated\n---\n")
	f.Fuzz(func(t *testing.T, doc string) {
		n := parseNote("fuzz/note", []byte(doc), "")
		first := n.format()
		again := parseNote("fuzz/note", first, "")
		if second := again.format(); string(first) != string(second) {
			t.Errorf("format is not stable for %q:\nfirst:  %q\nsecond: %q", doc, first, second)
		}
	})
}

func TestParseNoteID(t *testing.T) {
	tests := []struct {
		in      string
		want    NoteID
		wantErr bool
	}{
		{"projects/kbnook", "projects/kbnook", false},
		{"/people/ada.md", "people/ada", false},
		{"adr/0001-use-okf", "adr/0001-use-okf", false},
		{"v1.2_notes", "v1.2_notes", false},
		{"", "", true},
		{"../etc/passwd", "", true},
		{"a/../b", "", true},
		{"a//b", "", true},
		{"a/.hidden", "", true},
		{"Upper/Case", "", true},
		{"has space", "", true},
		{`back\slash`, "", true},
		{strings.Repeat("a", 201), "", true},
	}
	for _, tt := range tests {
		got, err := ParseNoteID(tt.in)
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("ParseNoteID(%q) = %q, %v; want %q, error %v", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestInsertLogEntry(t *testing.T) {
	tests := []struct {
		name, log, want string
	}{
		{
			"first entry",
			"# Notes Update Log\n",
			"# Notes Update Log\n\n## 2026-05-22\n* new\n",
		},
		{
			"same day goes first under its heading",
			"# Notes Update Log\n\n## 2026-05-22\n* old\n",
			"# Notes Update Log\n\n## 2026-05-22\n* new\n* old\n",
		},
		{
			"new day goes above older days",
			"# Notes Update Log\n\n## 2026-05-15\n* old\n",
			"# Notes Update Log\n\n## 2026-05-22\n* new\n\n## 2026-05-15\n* old\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := insertLogEntry(tt.log, "## 2026-05-22", "* new"); got != tt.want {
				t.Errorf("insertLogEntry:\ngot  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestSplitFrontmatterIgnoresLinesBeforeTheFirstKey(t *testing.T) {
	fields, body, ok := splitFrontmatter("---\nstray words\n  indented\ntitle: T\ntags: [a]\n---\nbody\n")
	if !ok || body != "body\n" {
		t.Fatalf("ok = %v, body = %q", ok, body)
	}
	if len(fields) != 2 || fields[0].key != "title" || fields[0].raw != "title: T" || fields[1].key != "tags" {
		t.Errorf("fields = %+v; the stray lines belong to no key and must not be attached to one", fields)
	}
}

func TestFieldShapes(t *testing.T) {
	doc := "---\n" +
		"literal: |\n  line one\n\n  line two\n" +
		"folded: >\n  line one\n  line two\n" +
		"generated:\n  by: claude/1\n  at: \"2026-12-20\"\n" +
		"flow: { by: ada, at: now }\n" +
		"---\n"
	fields, _, ok := splitFrontmatter(doc)
	if !ok || len(fields) != 4 {
		t.Fatalf("fields = %+v, ok = %v", fields, ok)
	}
	if got := fields[0].scalar(); got != "line one\nline two" {
		t.Errorf("literal block scalar = %q, want its lines joined by newlines, blanks dropped", got)
	}
	if got := fields[1].scalar(); got != "line one line two" {
		t.Errorf("folded block scalar = %q, want its lines joined by spaces", got)
	}
	if got := fields[2].mapping(); len(got) != 2 || got["by"] != "claude/1" || got["at"] != "2026-12-20" {
		t.Errorf("block mapping = %v", got)
	}
	if got := fields[3].mapping(); len(got) != 2 || got["by"] != "ada" || got["at"] != "now" {
		t.Errorf("flow mapping = %v", got)
	}
}

func TestUnquote(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`plain`, "plain"},
		{`  plain  `, "plain"},
		{`plain # comment`, "plain"},
		{`"a\tb"`, "a\tb"},
		{`"unterminated`, "unterminated"},
		{`'it''s'`, "it's"},
		{`# only a comment`, ""},
		{``, ""},
	} {
		if got := unquote(tc.in); got != tc.want {
			t.Errorf("unquote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExtraScalarOfAnAbsentKey(t *testing.T) {
	n := parseNote("a", []byte("---\ntitle: T\nadr_status: accepted\n---\nb\n"), "v")
	if got := n.extraScalar("adr_status"); got != "accepted" {
		t.Errorf("extraScalar(adr_status) = %q", got)
	}
	if got := n.extraScalar("superseded_by"); got != "" {
		t.Errorf("extraScalar of a key the note lacks = %q, want empty", got)
	}
	if got := (Note{}).ADRStatus(); got != "" {
		t.Errorf("ADRStatus of a plain note = %q, want empty", got)
	}
}

func TestNormalizeTagsDropsBlanks(t *testing.T) {
	got, err := normalizeTags([]string{"  ", "Go", "", "go", " Ops "})
	if err != nil || !slices.Equal(got, []string{"go", "ops"}) {
		t.Errorf("normalizeTags = %v, %v; want [go ops]", got, err)
	}
}

func TestIDErrors(t *testing.T) {
	err := invalid("id", "is %s", "bad")
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "id" || err.Error() != "id: is bad" {
		t.Errorf("invalid() = %#v, message %q; want field and reason joined", err, err)
	}

	for _, tc := range []struct {
		in      string
		wantErr string // part of the message; "" means valid
	}{
		{"agent-a", ""},
		{"a.b_c-1", ""},
		{"", "is empty"},
		{"Agent", "not a valid ID"},
		{"-lead", "not a valid ID"},
		{"has space", "not a valid ID"},
		{strings.Repeat("a", 65), "at most 64"},
	} {
		got, err := ParseNotebookID(tc.in)
		if tc.wantErr == "" {
			if err != nil || string(got) != tc.in {
				t.Errorf("ParseNotebookID(%q) = %q, %v", tc.in, got, err)
			}
			continue
		}
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Field != "notebook" || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("ParseNotebookID(%q) error = %v, want a notebook ValidationError containing %q", tc.in, err, tc.wantErr)
		}
	}

	deep := strings.Repeat("a/", maxNoteDepth) + "a" // maxNoteDepth+1 levels
	if _, err := ParseNoteID(deep); err == nil || !strings.Contains(err.Error(), "deeper than") {
		t.Errorf("ParseNoteID(%d levels) error = %v, want a depth error", maxNoteDepth+1, err)
	}
	if _, err := ParseNoteID(strings.Repeat("a/", maxNoteDepth-1) + "a"); err != nil {
		t.Errorf("ParseNoteID(%d levels) = %v, want it accepted", maxNoteDepth, err)
	}
	if _, err := ParseNoteID(strings.Repeat("a", maxNoteIDLen+1)); err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("over-long ID error = %v", err)
	}
	if _, err := ParseNoteID(".md"); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Errorf("ParseNoteID(.md) error = %v, want empty", err)
	}
}

func TestADRHelpers(t *testing.T) {
	t.Run("ParseADRStatus", func(t *testing.T) {
		for _, st := range []ADRStatus{ADRProposed, ADRAccepted, ADRRejected, ADRDeprecated} {
			if got, err := ParseADRStatus(string(st)); got != st || err != nil {
				t.Errorf("ParseADRStatus(%q) = %q, %v", st, got, err)
			}
		}
		_, err := ParseADRStatus("superseded")
		if err == nil || !strings.Contains(err.Error(), "adr_create") || !strings.Contains(err.Error(), "supersedes") {
			t.Errorf("superseded error = %v, want it to say how to supersede", err)
		}
		_, err = ParseADRStatus("done")
		if err == nil || !strings.Contains(err.Error(), `"done"`) || !strings.Contains(err.Error(), "proposed, accepted, rejected, deprecated") {
			t.Errorf("unknown status error = %v, want it to list the valid ones", err)
		}
	})
	t.Run("firstSentence", func(t *testing.T) {
		long := strings.Repeat("word ", 60) // 300 bytes, no period
		for _, tc := range []struct{ in, want string }{
			{"We use OKF. It is open.", "We use OKF."},
			{"One line\nwrapped. Second.", "One line wrapped."},
			{"First paragraph.\n\nSecond paragraph.", "First paragraph."},
			{"  spaced  ", "spaced"},
			{long, strings.TrimSpace(long[:strings.LastIndexByte(long[:200], ' ')]) + "…"},
			{strings.Repeat("x", 250), "…"}, // no space to cut at
		} {
			if got := firstSentence(tc.in); got != tc.want {
				t.Errorf("firstSentence(%.30q…) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})
	t.Run("findADR", func(t *testing.T) {
		notes := []Note{{ID: "adr/0001-first"}, {ID: "adr/0012-twelfth"}, {ID: "notes/plain"}}
		for _, tc := range []struct {
			ref     string
			want    NoteID
			wantErr bool
		}{
			{"1", "adr/0001-first", false},
			{"0001", "adr/0001-first", false},
			{"ADR-12", "adr/0012-twelfth", false},
			{"adr-0012", "adr/0012-twelfth", false},
			{" adr/0001-first ", "adr/0001-first", false},
			{"/adr/0001-first.md", "adr/0001-first", false},
		} {
			got, err := findADR(notes, tc.ref)
			if err != nil || got.ID != tc.want {
				t.Errorf("findADR(%q) = %q, %v; want %q", tc.ref, got.ID, err, tc.want)
			}
		}
		for _, ref := range []string{"7", "adr/0007-missing", "notes/plain"} {
			if _, err := findADR(notes, ref); !errors.Is(err, ErrNotFound) {
				t.Errorf("findADR(%q) error = %v, want ErrNotFound", ref, err)
			}
		}
		_, err := findADR(notes, "Not An ID!")
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Field != "id" {
			t.Errorf("findADR of a malformed ref error = %v, want an id ValidationError", err)
		}
	})
}

func TestSearchHelpers(t *testing.T) {
	t.Run("fold", func(t *testing.T) {
		for _, tc := range []struct{ in, want string }{
			{"passes", "pass"}, {"boxes", "box"}, {"searches", "search"}, {"wishes", "wish"}, {"buzzes", "buzz"}, {"quizzes", "quizz"}, {"sizes", "size"}, {"prizes", "priz"}, {"prize", "priz"},
			{"queried", "query"}, {"classes", "class"}, {"status", "status"},
		} {
			if got := fold(tc.in); got != tc.want {
				t.Errorf("fold(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})
	t.Run("occurrences of an identifier written as one word", func(t *testing.T) {
		rustfs := queryTerms("RustFS")[0]
		if rustfs.whole == "" {
			t.Fatal("RustFS should be a term with a whole form")
		}
		for _, tc := range []struct {
			text       string
			count      int
			start, end int
		}{
			{"deploy rustfs now", 1, 7, 13}, // written as one word
			{"deploy RustFS now", 1, 7, 13}, // written in parts
			{"rustfs and RustFS", 2, 0, 6},  // both; the first is cited
			{"rust and fs apart", 0, 0, 0},  // words in the wrong place
			{"nothing relevant here", 0, 0, 0},
		} {
			count, start, end := rustfs.occurrences(tokenize(tc.text))
			if count != tc.count || start != tc.start || end != tc.end {
				t.Errorf("occurrences in %q = %d [%d,%d), want %d [%d,%d)", tc.text, count, start, end, tc.count, tc.start, tc.end)
			}
		}
	})
	t.Run("snippet never splits a rune", func(t *testing.T) {
		body := strings.Repeat("é", 200) // 400 bytes, every rune two bytes
		// 101-80 = 21 and 103+200 = 303 are in the middle of a rune.
		got := snippet(body, 101, 103)
		want := "…" + strings.Repeat("é", 142) + "…"
		if !utf8.ValidString(got) || got != want {
			t.Errorf("snippet = %d runes %q…, want %d whole runes between ellipses", utf8.RuneCountInString(got), got[:8], utf8.RuneCountInString(want))
		}
	})
}
