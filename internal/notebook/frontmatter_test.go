package notebook

import (
	"slices"
	"strings"
	"testing"
	"time"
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
