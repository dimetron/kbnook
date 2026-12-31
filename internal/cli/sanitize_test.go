package cli

import (
	"html/template"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
)

// What a note may carry into a browser: the tags and attributes a document
// needs, and the link schemes it may point at.
func TestSanitizeKeepsWhatADocumentNeeds(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"prose is escaped", "a < b & c", "a &lt; b &amp; c"},
		{"a tag keeps its allowed attributes", `<a href="https://x.test" title="t" rel="noopener">x</a>`,
			`<a href="https://x.test" title="t">x</a>`},
		// The parser inserts the tbody a browser would insert anyway.
		{"a table keeps its shape", `<table><tr><td colspan="2">a</td></tr></table>`,
			`<table><tbody><tr><td colspan="2">a</td></tr></tbody></table>`},
		{"a void tag stays void", "a<br>b<hr>", "a<br>b<hr>"},
		{"a code span stays escaped", "&lt;script&gt;", "&lt;script&gt;"},
		{"an image keeps its source", `<img src="a.png" alt="a">`, `<img src="a.png" alt="a">`},
		{"a heading keeps its anchor", `<h2 id="why">Why</h2>`, `<h2 id="why">Why</h2>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sanitize(tt.in, "tools/hunk")
			if err != nil {
				t.Fatalf("sanitize(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// What a note may not carry: a script, a handler, an inline style, and a
// link that runs code instead of going somewhere.
func TestSanitizeDropsWhatRunsCode(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"a script tag is unwrapped, its text left", `<script>alert(1)</script>`, "alert(1)"},
		{"a handler is dropped", `<p onclick="alert(1)">x</p>`, `<p>x</p>`},
		{"an inline style is dropped", `<div style="color:red">x</div>`, `<div>x</div>`},
		{"a javascript link is not a link", `<a href="javascript:alert(1)">click</a>`, `<a>click</a>`},
		{"a data link is not a link", `<a href="data:text/html,<script>">x</a>`, `<a>x</a>`},
		{"an iframe is unwrapped", `<iframe src="https://evil.test"></iframe>`, ""},
		{"an embed is unwrapped", `<embed src="x.swf">`, ""},
		{"a form is unwrapped", `<form action="/x"><input name="a">send</form>`, "send"},
		{"a comment is dropped", "a<!-- hidden -->b", "ab"},
		{"an image that runs code is dropped whole", `<img src="javascript:alert(1)" alt="a">`, ""},
		{"a class from the note means nothing", `<p class="note">x</p>`, `<p>x</p>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sanitize(tt.in, "tools/hunk")
			if err != nil {
				t.Fatalf("sanitize(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// A link to another note in the report, or a page on the web, is safe; a
// scheme that runs code is not.
func TestSafeURL(t *testing.T) {
	for url, want := range map[string]bool{
		"https://example.com": true,
		"http://example.com":  true,
		"mailto:a@b.test":     true,
		"services/billing":    true,
		"../index.html":       true,
		"#a-heading":          true,
		"":                    true, // a same-page link
		"javascript:alert(1)": false,
		"JavaScript:alert(1)": false,
		"data:text/html,x":    false,
		"vbscript:x":          false,
		"file:///etc/passwd":  false,
	} {
		if got := safeURL(url, "tools/hunk"); got != want {
			t.Errorf("safeURL(%q) = %v, want %v", url, got, want)
		}
	}
}

// A report's own paths are plain: a note ID may nest, and its page sits
// beside it, so the way between two pages is the way between two notes.
func TestRelativeTo(t *testing.T) {
	tests := []struct {
		from, target, want string
	}{
		{"a", "index.html", "index.html"},
		{"tools/hunk", "index.html", "../index.html"},
		{"tools/hunk", "tools/hunk.html", "hunk.html"},
		{"tools/hunk", "themes/x.html", "../themes/x.html"},
		// The page of a/b/c is a/b/c.html, so its directory is a/b.
		{"a/b/c", "index.html", "../../index.html"},
		{"a/b/c", "a/b/d.html", "d.html"},
	}
	for _, tt := range tests {
		if got := relativeTo(notebook.NoteID(tt.from), tt.target); got != tt.want {
			t.Errorf("relativeTo(%q, %q) = %q, want %q", tt.from, tt.target, got, tt.want)
		}
	}
}

// siteOf is a report of empty notes with these IDs.
func siteOf(ids ...notebook.NoteID) *reportSite {
	var notes []reportNote
	for _, id := range ids {
		notes = append(notes, reportNote{Note: notebook.Note{ID: id}})
	}
	s := newReportSite(notebook.Notebook{}, notes)
	return &s
}

// rewriteLink sends a link that names a note to that note's page, keeps the
// anchor it asked for, and leaves every other target alone.
func TestRewriteLink(t *testing.T) {
	tests := []struct {
		from, target, want string
	}{
		{"tools/hunk", "/techniques/x.md", "../techniques/x.html"},
		{"tools/hunk", "sibling.md", "sibling.html"}, // relative to the note's directory
		{"tools/hunk", "../themes/deep.md", "../themes/deep.html"},
		{"tools/hunk", "/techniques/x.md#why", "../techniques/x.html#why"},
		{"tools/hunk", "/img/a.png?x", "../img/a.png?x"},     // from the root of the notebook
		{"tools/hunk", "/index.md#adr", "../index.html#adr"}, // the notebook's index is the report's
		{"tools/hunk", "https://example.com/a.md", "https://example.com/a.md"},
		{"tools/hunk", "notes.txt", "notes.txt"},
		{"tools/hunk", "#local", "#local"},
	}
	site := siteOf("techniques/x", "themes/deep", "tools/hunk", "tools/sibling")
	for _, tt := range tests {
		from := notebook.NoteID(tt.from)
		if got, ok := site.rewriteLink(from, from, tt.target); !ok || got != tt.want {
			t.Errorf("rewriteLink(%q, %q) = %q, %v; want %q", tt.from, tt.target, got, ok, tt.want)
		}
	}
	for _, target := range []string{"gone.md", "/log.md", "index.md", "Not-An-ID.md"} {
		if got, ok := site.rewriteLink("tools/hunk", "tools/hunk", target); ok {
			t.Errorf("rewriteLink to %q, which has no page = %q, want none", target, got)
		}
	}
}

// A description shown on the index carries no paragraph wrapper, so it sits
// beside the title rather than under it.
func TestInlineHTMLIsParagraphFree(t *testing.T) {
	inline := func(description string) template.HTML {
		return siteOf().inlineHTML(markdown(), notebook.Note{ID: "a", Description: description}, indexPage)
	}
	got := inline("A **bold** summary")
	if got != "A <strong>bold</strong> summary" {
		t.Errorf("inlineHTML = %q", got)
	}
	if empty := inline(""); empty != "" {
		t.Errorf("inlineHTML(\"\") = %q, want empty", empty)
	}
	if bad := inline("<script>x</script>"); strings.Contains(string(bad), "<script") {
		t.Errorf("inlineHTML kept a script: %q", bad)
	}
}

// Opened from file://, //host/share is a file on another machine, which
// Windows contacts to show an image. Browsers read a backslash as a slash and
// skip tabs and line ends.
func TestSanitizeMakesNetworkPathsWebAddresses(t *testing.T) {
	for _, target := range []string{"//host/a.png", `\\host/a.png`, `/\host/a.png`, "/\t/host/a.png", " //host/a.png", "///host/a.png"} {
		got, err := sanitize(`<img src="`+target+`"><a href="`+target+`">x</a>`, "tools/hunk")
		if want := `<img src="https://host/a.png"><a href="https://host/a.png">x</a>`; err != nil || got != want {
			t.Errorf("sanitize of %q = %q, %v; want %q", target, got, err, want)
		}
	}
}

func TestSanitizeChecksCitations(t *testing.T) {
	for target, kept := range map[string]bool{"https://x.test/a": true, "javascript:x": false, "../../a": false} {
		got, err := sanitize(`<q cite="`+target+`">x</q>`, "tools/hunk")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "cite=") != kept || !strings.Contains(got, "<q") {
			t.Errorf("sanitize of a citation of %q = %q, want it kept: %t", target, got, kept)
		}
	}
}

// A page opened from file:// must not show or link to files outside the
// report. Browsers read %2e as a dot and a backslash as a slash.
func TestSanitizeKeepsLocalPathsInsideTheReport(t *testing.T) {
	for target, inside := range map[string]bool{
		"a.png": true, "../a.png": true, "x/../../a.png": true, "100%.png": true, "../..a.png": true,
		"../../a.png": false, "..": true, "../..": false, "/etc/a.png": false, `..\..\a.png`: false,
		"%2e%2e/%2E%2E/a.png": false, "..%2f..%2fa.png": false, ".\t./../a.png": false, " /a.png": false,
		"../../a:b.png": false, "../../a.png?x#y": false,
		"b%2Fc/../../../a.png": false, "%2e%2e/%2e%2e/100%.png": false, "b/%2e%2E/a.png": true, "b%5cc.png": false,
		"C|/a.png": false, "c|\\a.png": false,
	} {
		got, err := sanitize(`<img src="`+target+`"><a href="`+target+`">x</a>`, "tools/hunk")
		if err != nil {
			t.Fatal(err)
		}
		if kept := strings.Contains(got, "src=") && strings.Contains(got, "href="); kept != inside {
			t.Errorf("sanitize of %q = %q, want it kept: %t", target, got, inside)
		}
	}
}
