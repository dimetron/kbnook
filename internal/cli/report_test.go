package cli_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dimetron/kbnook/internal/cli"
	"github.com/dimetron/kbnook/internal/filelock"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// read returns a file the report wrote, failing the test when it is missing.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the report file: %v", err)
	}
	return string(data)
}

// TestNotebookReportWritesASite checks what a person gets: an index listing
// every note, one page per note, and note-to-note links that open the page
// they name.
func TestNotebookReportWritesASite(t *testing.T) {
	sh := newShell(t)
	sh.run("notebook", "create", "team", "--title", "Team notes", "--description", "What the team knows")
	sh.run("note", "write", "services/billing", "--notebook", "team", "--title", "Billing",
		"--description", "How billing charges a card.", "--tags", "payments",
		"--body", "# Billing\n\nOwned by [Ada](/people/ada.md).\n")
	sh.run("note", "write", "people/ada", "--notebook", "team", "--title", "Ada",
		"--body", "On call for [billing](/services/billing.md) and [ghost](/ghost.md).\n")

	out := filepath.Join(t.TempDir(), "site")
	got := sh.json("notebook", "report", "team", "--out", out)
	if got["notebook"] != "team" || got["notes"] != float64(2) || got["pages"] != float64(3) {
		t.Fatalf("report --json = %v, want 2 notes and 3 pages", got)
	}

	index := readFile(t, filepath.Join(out, "index.html"))
	for _, want := range []string{
		"Team notes", "What the team knows",
		`href="services/billing.html"`, `href="people/ada.html"`,
		"How billing charges a card.",
		`<h2 id="people">people</h2>`, `<h2 id="services">services</h2>`,
	} {
		if !strings.Contains(index, want) {
			t.Errorf("the index lacks %q:\n%s", want, index)
		}
	}

	billing := readFile(t, filepath.Join(out, "services/billing.html"))
	for _, want := range []string{
		`<h1>Billing</h1>`,
		"<h1 id=\"billing\">Billing</h1>", // the note's own markdown
		`href="../people/ada.html"`,       // a link to a note in another directory
		`href="../index.html"`,            // the way back
		`<h2>Backlinks</h2>`,              // people/ada links here
		"payments",                        // the tags
	} {
		if !strings.Contains(billing, want) {
			t.Errorf("the billing page lacks %q:\n%s", want, billing)
		}
	}

	// A link to a note that does not exist is shown, but not as a link.
	ada := readFile(t, filepath.Join(out, "people/ada.html"))
	if !strings.Contains(ada, `<span class="missing">ghost</span>`) {
		t.Errorf("a link to a missing note should be marked, not clickable:\n%s", ada)
	}
	if strings.Contains(ada, "ghost.html") || !strings.Contains(ada, "and ghost.") {
		t.Errorf("the ada page links to a page that was never written:\n%s", ada)
	}
}

// A report reads like the note does: markdown rendered, tables and raw HTML
// kept, and a summary of the note's metadata above the body.
func TestNotebookReportRendersMarkdown(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "table", "--title", "Table", "--type", "Playbook",
		"--tags", "ops, runbook", "--description", "A **bold** summary", "--stale-after", "2020-01-01",
		"--body", "# Title\n\n| a | b |\n| --- | --- |\n| one<br>two | three |\n\n```go\nx := 1\n```\n")

	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	page := readFile(t, filepath.Join(out, "table.html"))
	for _, want := range []string{
		"<table>", "<td>one<br>two</td>", // GitHub tables, and the raw HTML inside them
		"<pre><code>x := 1",                 // the class a note asks for is dropped, the code stays
		"A <strong>bold</strong> summary",   // the description as markdown
		"Playbook", "ops, runbook", "stale", // frontmatter and the expiry badge
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	index := readFile(t, filepath.Join(out, "index.html"))
	if !strings.Contains(index, `class="chip stale"`) {
		t.Errorf("a stale note is not flagged on the index:\n%s", index)
	}
}

// A note is written by an agent, so a report that opened in a browser must
// not be able to run what a note says.
func TestNotebookReportDropsDangerousMarkup(t *testing.T) {
	sh := newShell(t)
	// A blank line separates the raw HTML blocks from the markdown around
	// them, as CommonMark requires: without one the link is not a link.
	sh.run("note", "write", "evil", "--body", strings.Join([]string{
		"# Evil",
		"",
		"<script>alert(1)</script>",
		"",
		"<img src=\"javascript:alert(2)\" alt=\"bad\">",
		"",
		"[click](javascript:alert(3)) and [fine](https://example.com)",
		"",
		"<iframe src=\"https://evil.example\"></iframe>",
		"",
		"<div onclick=\"alert(4)\" style=\"color:red\">styled</div>",
	}, "\n"))

	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	page := readFile(t, filepath.Join(out, "evil.html"))
	for _, banned := range []string{"<script", "javascript:", "onclick", "style=", "<iframe"} {
		if strings.Contains(strings.ToLower(page), banned) {
			t.Errorf("the page carries %q:\n%s", banned, page)
		}
	}
	for _, kept := range []string{"alert(1)", "styled", `href="https://example.com"`, ">click</a>"} {
		if !strings.Contains(page, kept) {
			t.Errorf("the page lost %q, which is safe:\n%s", kept, page)
		}
	}
}

// A report says where it went, and a second run replaces its own pages.
func TestNotebookReportIsRepeatable(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "first")
	out := filepath.Join(t.TempDir(), "site")
	if got := sh.run("notebook", "report", "mine", "--out", out); !strings.Contains(got, "2 pages for 1 notes") {
		t.Errorf("report printed %q", got)
	}
	// A file the report did not write is left alone; its own are replaced.
	mine := filepath.Join(out, "keep.txt")
	if err := os.WriteFile(mine, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh.run("note", "write", "a", "--body", "second")
	sh.run("notebook", "report", "mine", "--out", out)
	if got := readFile(t, filepath.Join(out, "a.html")); !strings.Contains(got, "second") || strings.Contains(got, "first") {
		t.Errorf("the second report did not replace the page:\n%s", got)
	}
	if got := readFile(t, mine); got != "keep me" {
		t.Errorf("the report touched a file it did not write: %q", got)
	}
}

// Arguments are checked before the store is opened, and name the next step.
func TestNotebookReportArgumentErrors(t *testing.T) {
	sh := newShell(t)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"without an ID", []string{"notebook", "report"}, "want <id>"},
		{"without --out", []string{"notebook", "report", "mine"}, "--out"},
		{"with an invalid ID", []string{"notebook", "report", "Bad Name", "--out", "x"}, "invalid"},
		{"in a missing notebook", []string{"notebook", "report", "nope", "--out", "x"}, "kbnook notebook create"},
		{"in a missing default notebook", []string{"notebook", "report", "mine", "--out", "x"}, "kbnook notebook create"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := sh.try("", tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
			if out != "" {
				t.Errorf("a failed command printed %q", out)
			}
		})
	}
}

// A description is written beside its note and shown on two pages, so its
// links must open the right page from both.
func TestNotebookReportLinksInDescriptions(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "people/ada", "--body", "Ada.")
	sh.run("note", "write", "services/refunds", "--body", "Refunds.")
	sh.run("note", "write", "services/refunds-eu", "--body", "Listed before refunds: '-' sorts before '.'.")
	sh.run("note", "write", "services/billing", "--body", "Billing.", "--description",
		"By [Ada](/people/ada.md), with [refunds](refunds.md#who) and [nobody](/ghost.md), [below](#more), [sheet](rates.csv?v=1), [site](https://x.test/) and [guide](//x.test/guide.md)")

	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	for page, want := range map[string]string{
		"services/billing.html": `By <a href="../people/ada.html">Ada</a>, with <a href="refunds.html#who">refunds</a> and nobody, <a href="#more">below</a>, <a href="rates.csv?v=1">sheet</a>, <a href="https://x.test/">site</a> and <a href="https://x.test/guide.md">guide</a>`,
		"index.html":            `By <a href="people/ada.html">Ada</a>, with <a href="services/refunds.html#who">refunds</a> and nobody, <a href="services/billing.html#more">below</a>, <a href="services/rates.csv?v=1">sheet</a>, <a href="https://x.test/">site</a> and <a href="https://x.test/guide.md">guide</a>`,
	} {
		if got := readFile(t, filepath.Join(out, page)); !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", page, want, got)
		}
	}
}

// A page of a note that is gone would keep publishing what was deleted.
func TestNotebookReportRemovesPagesOfDeletedNotes(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "keep", "--body", "Kept.")
	sh.run("note", "write", "people/ada", "--body", "A secret.")
	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	other := filepath.Join(out, "people", "photo.html")
	if err := os.WriteFile(other, []byte("not kbnook's"), 0o644); err != nil {
		t.Fatal(err)
	}

	sh.run("note", "delete", "people/ada")
	sh.run("notebook", "report", "mine", "--out", out)
	if _, err := os.Stat(filepath.Join(out, "people", "ada.html")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the page of a deleted note is still there: %v", err)
	}
	if got := readFile(t, other); got != "not kbnook's" {
		t.Errorf("the report touched a file it did not write: %q", got)
	}
	readFile(t, filepath.Join(out, "keep.html"))
}

// A report writes nothing at all when it would replace a file that is not
// its own.
func TestNotebookReportRefusesFilesItDidNotWrite(t *testing.T) {
	outside := func(t *testing.T) string {
		file := filepath.Join(t.TempDir(), "outside.html")
		if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, out string) (mine string) // returns a file that must stay as it is
		want  string
	}{
		{"an index page", func(t *testing.T, out string) string {
			file := filepath.Join(out, "index.html")
			if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			return file
		}, "index.html"},
		{"a link to a file elsewhere", func(t *testing.T, out string) string {
			file := outside(t)
			if err := os.Symlink(file, filepath.Join(out, "a.html")); err != nil {
				t.Skip(err)
			}
			return file
		}, "a.html"},
		{"a directory that is a link elsewhere", func(t *testing.T, out string) string {
			file := outside(t)
			if err := os.Symlink(filepath.Dir(file), filepath.Join(out, "people")); err != nil {
				t.Skip(err)
			}
			return file
		}, "people"},
		{"a page that is a directory", func(t *testing.T, out string) string {
			file := filepath.Join(out, "people", "ada.html", "mine.txt")
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			return file
		}, "ada.html"},
		{"the report of another notebook", func(t *testing.T, out string) string {
			sh := newShell(t)
			sh.run("notebook", "create", "team")
			sh.run("notebook", "report", "team", "--out", out)
			file := filepath.Join(out, "index.html")
			if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			return file
		}, "team"},
		{"a list of pages it cannot read", func(t *testing.T, out string) string {
			file := filepath.Join(out, ".kbnook-report.json")
			if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			return file
		}, ".kbnook-report.json"},
		{"a list of pages that is a link to another report's", func(t *testing.T, out string) string {
			sh := newShell(t)
			sh.run("note", "write", "a", "--body", "Nested.")
			sh.run("notebook", "report", "mine", "--out", filepath.Join(out, "nested"))
			if err := os.Symlink(filepath.Join("nested", ".kbnook-report.json"), filepath.Join(out, ".kbnook-report.json")); err != nil {
				t.Skip(err)
			}
			file := filepath.Join(out, "index.html")
			if err := os.WriteFile(file, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			return file
		}, ".kbnook-report.json"},
		{"a list of pages that names a file elsewhere", func(t *testing.T, out string) string {
			file := outside(t)
			rel, err := filepath.Rel(out, file)
			if err != nil {
				t.Fatal(err)
			}
			list := `{"notebook": "mine", "pages": ["` + filepath.ToSlash(rel) + `"]}`
			if err := os.WriteFile(filepath.Join(out, ".kbnook-report.json"), []byte(list), 0o644); err != nil {
				t.Fatal(err)
			}
			return file
		}, ".kbnook-report.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sh := newShell(t)
			sh.run("note", "write", "a", "--body", "A.")
			sh.run("note", "write", "people/ada", "--body", "Ada.")
			out := t.TempDir()
			mine := tt.setup(t, out)
			before := readFile(t, mine)
			if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one naming %q", err, tt.want)
			}
			if got := readFile(t, mine); got != before {
				t.Errorf("the report changed a file that is not its own to %q", got)
			}
			if _, err := os.Stat(filepath.Join(out, "a.html")); err == nil && tt.want != "a.html" {
				t.Error("the report wrote a page before it refused")
			}
		})
	}
}

// The directory of a page an earlier report wrote may since have become a
// link to another one, where a file of the same name is not a page.
func TestNotebookReportRefusesRedirectedDirectories(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "people/ada", "--body", "Ada.")
	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	if err := os.Rename(filepath.Join(out, "people"), filepath.Join(out, "staff")); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(out, "staff", "ada.html")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("staff", filepath.Join(out, "people")); err != nil {
		t.Skip(err)
	}
	for _, step := range []string{"replace", "remove"} {
		if step == "remove" {
			sh.run("note", "delete", "people/ada")
		}
		if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), "people") {
			t.Errorf("%s: error = %v, want one naming people", step, err)
		}
		if got := readFile(t, mine); got != "mine" {
			t.Errorf("%s: the report changed a file that is not its own to %q", step, got)
		}
	}
}

// The same when the link is where an old page was and a directory must be.
func TestNotebookReportRefusesALinkForAnOldPage(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	out := t.TempDir()
	sh.run("notebook", "report", "mine", "--out", out)
	page := filepath.Join(out, "a.html")
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(out, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", page); err != nil {
		t.Skip(err)
	}
	sh.run("note", "delete", "a")
	sh.run("note", "write", "a.html/b", "--body", "B.")
	if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), "a.html") {
		t.Errorf("error = %v, want one naming a.html", err)
	}
	if _, err := os.Stat(filepath.Join(out, "other", "b.html")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the report wrote through a link: %v", err)
	}
}

// A list of pages can only name files that a report could have written.
func TestNotebookReportRefusesAListNoReportWrote(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	for _, list := range []string{
		`"pages": [".private/mine.html"]`, `"pages": ["x/../mine.html"]`, `"pages": ["../mine.html"]`,
		`"pages": ["log.html"]`, `"pages": ["sub/index.html"]`,
		`"pages": [], "dirs": [".private"]`, `"pages": [], "dirs": ["x/.."]`, `"pages": [], "pending": {".private/mine.html": "x"}`,
	} {
		out := t.TempDir()
		mine := filepath.Join(out, ".private", "mine.html")
		if err := os.Mkdir(filepath.Dir(mine), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, ".kbnook-report.json"), []byte(`{"notebook": "mine", `+list+`}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil {
			t.Errorf("a report took the list %s", list)
		}
		if _, err := os.Stat(mine); err != nil {
			t.Errorf("%s: %v", list, err)
		}
	}
}

// A file that looks like the report's own temporary one is still the user's.
func TestNotebookReportLeavesNoTemporaryFiles(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	out := t.TempDir()
	mine := filepath.Join(out, ".kbnook-report.json.tmp")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh.run("notebook", "report", "mine", "--out", out)
	if got := readFile(t, mine); got != "mine" {
		t.Errorf("the report changed a file that is not its own to %q", got)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{".kbnook-report.json", ".kbnook-report.json.tmp", ".kbnook-report.lock", "a.html", "index.html"}; !slices.Equal(names, want) {
		t.Errorf("the directory holds %v, want %v", names, want)
	}
}

// A report that failed halfway owns the pages it wrote and no others: a file
// someone put where a page was still to come is theirs.
func TestNotebookReportAfterOneThatFailed(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	sh.run("note", "write", "sub/z", "--body", "Z.")
	fail := func(t *testing.T) (out string) {
		out = t.TempDir()
		sub := filepath.Join(out, "sub")
		if err := os.Mkdir(sub, 0o555); err != nil {
			t.Fatal(err)
		}
		if f, err := os.Create(filepath.Join(sub, "probe")); err == nil {
			f.Close()
			t.Skip("this user can write to a read-only directory")
		}
		if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil {
			t.Fatal("a report to a read-only directory succeeded")
		}
		readFile(t, filepath.Join(out, "a.html"))
		if err := os.Chmod(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Run("runs again", func(t *testing.T) {
		out := fail(t)
		sh.run("notebook", "report", "mine", "--out", out)
		readFile(t, filepath.Join(out, "sub", "z.html"))
	})
	t.Run("does not own what it removed or never made", func(t *testing.T) {
		sh := newShell(t)
		sh.run("note", "write", "a", "--body", "A.")
		sh.run("note", "write", "old", "--body", "Old.")
		out := t.TempDir()
		sh.run("notebook", "report", "mine", "--out", out)
		// This one removes old.html and fails before it makes zz.
		sh.run("note", "delete", "old")
		sh.run("note", "write", "sub/deep/n", "--body", "N.")
		sh.run("note", "write", "zz/n", "--body", "N.")
		if err := os.Mkdir(filepath.Join(out, "sub"), 0o555); err != nil {
			t.Fatal(err)
		}
		if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil {
			t.Skip("this user can write to a read-only directory")
		}
		// Now someone else uses the names.
		mine, dir := filepath.Join(out, "old.html"), filepath.Join(out, "zz")
		if _, err := os.Stat(mine); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("old.html: %v, want it removed", err)
		}
		if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(out, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		sh.run("note", "delete", "zz/n")
		sh.run("notebook", "report", "mine", "--out", out)
		if got := readFile(t, mine); got != "mine" {
			t.Errorf("old.html = %q, want the other file", got)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("the report removed a directory it did not make: %v", err)
		}
	})
	t.Run("does not forget a page it cannot look at", func(t *testing.T) {
		out := t.TempDir()
		page := filepath.Join(out, "sub", "gone.html")
		if err := os.Mkdir(filepath.Dir(page), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(page, []byte("page"), 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte("page"))
		list := `{"notebook": "mine", "pages": [], "pending": {"sub/gone.html": "` + hex.EncodeToString(sum[:]) + `"}}`
		if err := os.WriteFile(filepath.Join(out, ".kbnook-report.json"), []byte(list), 0o644); err != nil {
			t.Fatal(err)
		}
		sh := newShell(t)
		sh.run("note", "write", "a", "--body", "A.")
		if err := os.Chmod(filepath.Dir(page), 0); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(page); err == nil {
			t.Skip("this user can look into any directory")
		}
		_, _, err := sh.try("", "notebook", "report", "mine", "--out", out)
		if err := os.Chmod(filepath.Dir(page), 0o755); err != nil {
			t.Fatal(err)
		}
		if err == nil {
			t.Error("the report succeeded without looking at a page it may own")
		}
		sh.run("notebook", "report", "mine", "--out", out)
		if _, err := os.Stat(page); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the page of a note that is gone is still there: %v", err)
		}
	})
	t.Run("does not follow a link that took the place of a page", func(t *testing.T) {
		out := fail(t)
		// The content is that of a page, so only the link gives it away.
		var list struct{ Pending map[string]string }
		if err := json.Unmarshal([]byte(readFile(t, filepath.Join(out, ".kbnook-report.json"))), &list); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte("mine"))
		list.Pending["sub/z.html"] = hex.EncodeToString(sum[:])
		data, err := json.Marshal(map[string]any{"notebook": "mine", "pages": []string{}, "pending": list.Pending})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, ".kbnook-report.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "other.txt"), []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("..", "other.txt"), filepath.Join(out, "sub", "z.html")); err != nil {
			t.Skip(err)
		}
		if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), "z.html") {
			t.Errorf("error = %v, want one naming z.html", err)
		}
	})
	t.Run("leaves a file that took the place of a page", func(t *testing.T) {
		out := fail(t)
		mine := filepath.Join(out, "sub", "z.html")
		if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), "z.html") {
			t.Errorf("error = %v, want one naming z.html", err)
		}
		if got := readFile(t, mine); got != "mine" {
			t.Errorf("the report changed a file that is not its own to %q", got)
		}
	})
}

// The lock file must not be a way to make or lock some other file.
func TestNotebookReportRefusesALinkedLock(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	out := t.TempDir()
	if err := os.Symlink("elsewhere", filepath.Join(out, ".kbnook-report.lock")); err != nil {
		t.Skip(err)
	}
	if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), ".kbnook-report.lock") {
		t.Errorf("error = %v, want one naming the lock", err)
	}
	if _, err := os.Stat(filepath.Join(out, "elsewhere")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the report made the file its lock points to: %v", err)
	}
}

// A report that waits for another one can be interrupted, and has then
// changed nothing.
func TestNotebookReportCanceledWhileWaiting(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	sh.run("note", "write", "b", "--body", "B.")
	out := t.TempDir()
	sh.run("notebook", "report", "mine", "--out", out)
	sh.run("note", "delete", "b")

	lock, err := os.OpenFile(filepath.Join(out, ".kbnook-report.lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := filelock.Lock(lock); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- cli.Run(ctx, cli.Config{
			Open: func(context.Context) (*notebook.Service, error) {
				st, err := store.OpenFS(sh.dir)
				if err != nil {
					return nil, err
				}
				return notebook.NewService(st), nil
			},
			DefaultNotebook: "mine", Stdout: io.Discard, Stderr: io.Discard,
		}, []string{"notebook", "report", "mine", "--out", out})
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want the context's", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the report still waits for the lock after it was canceled")
		lock.Close()
		<-done
	}
	readFile(t, filepath.Join(out, "b.html"))
}

// A link to a heading must land on it, so headings get the IDs that people
// write links for: those of GitHub.
func TestNotebookReportHeadingIDs(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "# api_version\n\n## 使い方\n\n## What's *new*, in `v2.1`?\n\n## Setup\n\n## Setup\n\n## !\n\n## [Linked](b.md) &amp; ![logo](x.png) `code_x`\n\n## Setup-1\n")
	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	page := readFile(t, filepath.Join(out, "a.html"))
	for _, want := range []string{`<h1 id="api_version">`, `<h2 id="使い方">`, `<h2 id="whats-new-in-v21">`, `<h2 id="setup">`, `<h2 id="setup-1">`, `<h2 id="linked---code_x">`, `<h2 id="setup-1-1">`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s:\n%s", want, page[strings.Index(page, "<article>"):])
		}
	}
}

// A description that is a heading must not take the ID of one in the body.
func TestNotebookReportDescriptionHasNoHeadingID(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "setup/a", "--description", "# Setup", "--body", "## Setup\n")
	out := t.TempDir()
	sh.run("notebook", "report", "mine", "--out", out)
	for _, name := range []string{"index.html", "setup/a.html"} {
		page := readFile(t, filepath.Join(out, filepath.FromSlash(name)))
		if n := strings.Count(page, `id="setup"`); n != 1 || !strings.Contains(page, `<h2 id="setup">`) {
			t.Errorf("%s has the ID setup %d times, want it once, on the h2", name, n)
		}
	}
}

// The index has a heading for each directory, and links to index.md#dir.
func TestNotebookReportIndexHeadingIDs(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "deep/b", "--body", "[up](/index.md#deep)")
	sh.run("notebook", "create", "hb", "--title", "Team Handbook")
	sh.run("note", "write", "root", "--notebook", "hb", "--body", "Root.")
	hb := filepath.Join(t.TempDir(), "hb")
	sh.run("notebook", "report", "hb", "--out", hb)
	// The notes at the root are under the notebook's title in index.md.
	if page := readFile(t, filepath.Join(hb, "index.html")); !strings.Contains(page, `<h2 id="team-handbook">`) {
		t.Errorf("the index has no heading for the notes at its root:\n%s", page)
	}
	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	if page := readFile(t, filepath.Join(out, "deep", "b.html")); !strings.Contains(page, `href="../index.html#deep"`) {
		t.Errorf("the link to the index is not there:\n%s", page)
	}
	if page := readFile(t, filepath.Join(out, "index.html")); !strings.Contains(page, `<h2 id="deep">`) {
		t.Errorf("the index has no heading to land on:\n%s", page)
	}
}

// Many headings of one name must not each search all the numbers before it.
func TestNotebookReportManyEqualHeadings(t *testing.T) {
	sh := newShell(t)
	if _, _, err := sh.try(strings.Repeat("# a\n\n", 30000), "note", "write", "a", "--body-file", "-"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	sh.run("notebook", "report", "mine", "--out", filepath.Join(t.TempDir(), "site"))
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the report took %s", d)
	}
}

// A directory the report made and could not remove, since it held a file of
// someone's, still gives way once that file is gone.
func TestNotebookReportReplacesADirectoryItLeft(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a.html/b", "--body", "B.")
	sh.run("note", "write", "c", "--body", "C.")
	out := t.TempDir()
	sh.run("notebook", "report", "mine", "--out", out)
	mine := filepath.Join(out, "a.html", "mine.txt")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh.run("note", "delete", "a.html/b")
	sh.run("notebook", "report", "mine", "--out", out)
	readFile(t, mine)
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	sh.run("note", "write", "a", "--body", "A.")
	sh.run("notebook", "report", "mine", "--out", out)
	readFile(t, filepath.Join(out, "a.html"))
}

// A directory that was there before the report stays when its pages go.
func TestNotebookReportKeepsDirectoriesItDidNotMake(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "drafts/sub/a", "--body", "A.")
	sh.run("note", "write", "b", "--body", "B.")
	out := t.TempDir()
	if err := os.Mkdir(filepath.Join(out, "drafts"), 0o755); err != nil {
		t.Fatal(err)
	}
	sh.run("notebook", "report", "mine", "--out", out)
	sh.run("notebook", "report", "mine", "--out", out) // still knows which it made
	sh.run("note", "delete", "drafts/sub/a")
	sh.run("notebook", "report", "mine", "--out", out)
	if _, err := os.Stat(filepath.Join(out, "drafts")); err != nil {
		t.Errorf("the report removed a directory it did not make: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "drafts", "sub")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the report left the directory it made: %v", err)
	}
}

// An empty directory where a page should go is not the report's to remove.
func TestNotebookReportKeepsEmptyDirectories(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "b", "--body", "B.")
	sh.run("note", "write", "a.html/b", "--body", "B.")
	for _, dir := range []string{"a.html", "a.html/drafts"} {
		out := t.TempDir()
		if dir == "a.html/drafts" { // beside an old page
			sh.run("notebook", "report", "mine", "--out", out)
		}
		mine := filepath.Join(out, filepath.FromSlash(dir))
		if err := os.MkdirAll(mine, 0o755); err != nil {
			t.Fatal(err)
		}
		sh.run("note", "delete", "a.html/b")
		sh.run("note", "write", "a", "--body", "A.")
		if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), "a.html") {
			t.Errorf("%s: error = %v, want one naming a.html", dir, err)
		}
		if _, err := os.Stat(mine); err != nil {
			t.Errorf("the report removed the directory %s: %v", dir, err)
		}
		sh.run("note", "delete", "a")
		sh.run("note", "write", "a.html/b", "--body", "B.")
	}
}

// The page of note "a" is a.html, which is also the directory of note
// "a.html/b".
func TestNotebookReportPageAndDirectoryOfOneName(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	sh.run("note", "write", "a.html/b", "--body", "B.")
	out := t.TempDir()
	if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), filepath.FromSlash("a.html/b.html")) {
		t.Errorf("error = %v, want one naming a.html/b.html", err)
	}
	if entries, err := os.ReadDir(out); err != nil || len(entries) != 1 || entries[0].Name() != ".kbnook-report.lock" {
		t.Errorf("a refused report left %v, %v; want only its lock", entries, err)
	}
	sh.run("note", "write", "deep/a", "--notebook", "mine", "--body", "A.")
	sh.run("note", "write", "deep/a.html/b", "--body", "B.")
	sh.run("note", "delete", "a.html/b")
	if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), filepath.FromSlash("deep/a.html/b.html")) {
		t.Errorf("error = %v, want one naming deep/a.html/b.html", err)
	}
	if _, err := os.Stat(filepath.Join(out, "a.html")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused report wrote a page: %v", err)
	}
	sh.run("note", "delete", "deep/a")
	sh.run("note", "delete", "deep/a.html/b")
	sh.run("note", "write", "a.html/b", "--body", "B.")
	// With one of the two gone, the other can take its place.
	sh.run("note", "delete", "a.html/b")
	sh.run("notebook", "report", "mine", "--out", out)
	sh.run("note", "delete", "a")
	sh.run("note", "write", "a.html/b", "--body", "B.")
	sh.run("notebook", "report", "mine", "--out", out)
	readFile(t, filepath.Join(out, "a.html", "b.html"))
	// Also when the page gives way to a deeper directory.
	out = t.TempDir()
	sh.run("note", "delete", "a.html/b")
	sh.run("note", "write", "a", "--body", "A.")
	sh.run("notebook", "report", "mine", "--out", out)
	sh.run("note", "delete", "a")
	sh.run("note", "write", "a.html/sub/b", "--body", "B.")
	sh.run("notebook", "report", "mine", "--out", out)
	readFile(t, filepath.Join(out, "a.html", "sub", "b.html"))

	// And back, unless the directory holds something else.
	sh.run("note", "delete", "a.html/sub/b")
	sh.run("note", "write", "a", "--body", "A.")
	mine := filepath.Join(out, "a.html", "sub", "mine.txt")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), "a.html") {
		t.Errorf("error = %v, want one naming a.html", err)
	}
	readFile(t, mine)
	readFile(t, filepath.Join(out, "a.html", "sub", "b.html"))
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	sh.run("notebook", "report", "mine", "--out", out)
	readFile(t, filepath.Join(out, "a.html"))

	// Not when a link has the name of the old page in it.
	sh.run("note", "delete", "a")
	sh.run("note", "write", "a.html/sub/b", "--body", "B.")
	sh.run("note", "write", "0", "--body", "Zero.")
	sh.run("notebook", "report", "mine", "--out", out)
	old := filepath.Join(out, "a.html", "sub", "b.html")
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("elsewhere", old); err != nil {
		t.Skip(err)
	}
	list := readFile(t, filepath.Join(out, ".kbnook-report.json"))
	sh.run("note", "delete", "a.html/sub/b")
	sh.run("note", "write", "a", "--body", "A.")
	if _, _, err := sh.try("", "notebook", "report", "mine", "--out", out); err == nil || !strings.Contains(err.Error(), "no report wrote it") {
		t.Errorf("error = %v, want the directory refused", err)
	}
	if got := readFile(t, filepath.Join(out, ".kbnook-report.json")); got != list {
		t.Errorf("a refused report changed the list of pages to %s", got)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}

	// And with a report in between that has neither.
	sh.run("note", "delete", "a")
	sh.run("note", "write", "a.html/sub/b", "--body", "B.")
	sh.run("notebook", "report", "mine", "--out", out)
	sh.run("note", "delete", "a.html/sub/b")
	sh.run("notebook", "report", "mine", "--out", out)
	sh.run("note", "write", "a", "--body", "A.")
	sh.run("notebook", "report", "mine", "--out", out)
	readFile(t, filepath.Join(out, "a.html"))
}

// Of two reports of different notebooks written to one directory at the same
// time, one wins and the other is refused.
func TestNotebookReportsAtTheSameTime(t *testing.T) {
	sh := newShell(t)
	ids := []string{"one", "two"}
	for _, id := range ids {
		sh.run("notebook", "create", id)
		for i := range 30 {
			sh.run("note", "write", fmt.Sprintf("%s/n%d", id, i), "--notebook", id, "--body", "text")
		}
	}
	for range 5 {
		out := t.TempDir()
		errs := make([]error, len(ids))
		var wg sync.WaitGroup
		for i, id := range ids {
			cfg := cli.Config{Open: func(context.Context) (*notebook.Service, error) {
				st, err := store.OpenFS(sh.dir)
				if err != nil {
					return nil, err
				}
				return notebook.NewService(st), nil
			}}
			wg.Go(func() { _, _, errs[i] = tryWith(t, cfg, "notebook", "report", id, "--out", out) })
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("errors = %v; want exactly one", errs)
		}
		for i, id := range ids {
			if _, err := os.Stat(filepath.Join(out, id)); (err == nil) != (errs[i] == nil) {
				t.Errorf("the pages of %s are there: %v; its report failed: %v", id, err == nil, errs[i])
			}
		}
	}
}

func TestNotebookReportKeepsTasksAndFootnotes(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "- [x] Done\n- [ ] Pending\n\nA claim.[^1]\n\n[^1]: The source.\n")
	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	page := readFile(t, filepath.Join(out, "a.html"))
	for _, want := range []string{"<li>☑ Done", "<li>☐ Pending", `<sup id="fnref:1"><a href="#fn:1">1</a></sup>`, `<li id="fn:1">`, `href="#fnref:1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page[strings.Index(page, "<article>"):])
		}
	}
	if strings.Contains(page, "<input") {
		t.Error("the page has a form control")
	}
}

// A page that was replaced by a link since the last report is written as a
// page again, not through the link.
func TestNotebookReportDoesNotWriteThroughLinks(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.")
	out := filepath.Join(t.TempDir(), "site")
	sh.run("notebook", "report", "mine", "--out", out)
	mine := filepath.Join(t.TempDir(), "outside.html")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(out, "a.html")
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mine, page); err != nil {
		t.Skip(err)
	}
	sh.run("notebook", "report", "mine", "--out", out)
	if got := readFile(t, mine); got != "mine" {
		t.Errorf("the report wrote through a link: %q", got)
	}
	if got := readFile(t, page); !strings.Contains(got, "A.") {
		t.Errorf("the page was not written again: %q", got)
	}
}

// A report killed between writing a page and renaming it leaves the page under
// the temporary name it listed. The next one removes it, since it may be of a
// note deleted since, and no other file that is only named like it.
func TestNotebookReportRemovesTheTemporaryPageOfOneThatWasKilled(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.\n")
	const left, other = ".kbnook-report-ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp", ".kbnook-report-ZYXWVUTSRQPONMLKJIHGFEDCBA.tmp"
	report := func(t *testing.T, list string) (string, error) {
		out := t.TempDir()
		files := map[string]string{left: "text", other: "text"}
		if list != "" {
			files[".kbnook-report.json"] = list
		}
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(out, name), []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, _, err := sh.try("", "notebook", "report", "mine", "--out", out)
		return out, err
	}
	t.Run("listed", func(t *testing.T) {
		out, err := report(t, `{"notebook": "mine", "pages": [], "temporary": "`+left+`"}`)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(out, left)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the temporary page is still there (%v)", err)
		}
		readFile(t, filepath.Join(out, other))
		if list := readFile(t, filepath.Join(out, ".kbnook-report.json")); strings.Contains(list, "temporary") {
			t.Errorf("a report that finished lists a temporary file: %s", list)
		}
	})
	t.Run("not listed", func(t *testing.T) {
		out, err := report(t, "")
		if err != nil {
			t.Fatal(err)
		}
		readFile(t, filepath.Join(out, left))
	})
	t.Run("a list that names another file", func(t *testing.T) {
		if _, err := report(t, `{"notebook": "mine", "pages": [], "temporary": "notes.txt"}`); err == nil || !strings.Contains(err.Error(), "notes.txt") {
			t.Errorf("error = %v, want one about notes.txt", err)
		}
	})
}

// errHook is a context that calls hook whenever it is asked for its error,
// which a report does between its steps.
type errHook struct {
	context.Context
	hook func()
}

func (c errHook) Err() error { c.hook(); return c.Context.Err() }

// A file another program creates after the report checked the directory is kept
// too: the report fails instead of replacing it.
func TestNotebookReportKeepsAFileCreatedWhileItRuns(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "A.\n")
	out := t.TempDir()
	page := filepath.Join(out, "a.html")
	var list string
	ctx := errHook{t.Context(), func() {
		// The list of pages is there once the check has passed.
		data, err := os.ReadFile(filepath.Join(out, ".kbnook-report.json"))
		if err != nil {
			return
		}
		list = string(data)
		if err := os.WriteFile(page, []byte("mine"), 0o644); err != nil {
			t.Error(err)
		}
	}}
	st, err := store.OpenFS(sh.dir)
	if err != nil {
		t.Fatal(err)
	}
	err = cli.Run(ctx, cli.Config{
		Open:            func(context.Context) (*notebook.Service, error) { return notebook.NewService(st), nil },
		DefaultNotebook: "mine", Stdout: io.Discard, Stderr: io.Discard,
	}, []string{"notebook", "report", "mine", "--out", out})
	if err == nil || !strings.Contains(err.Error(), "no report wrote it") {
		t.Errorf("error = %v, want one about a file no report wrote", err)
	}
	if !strings.Contains(list, `"temporary": ".kbnook-report-`) {
		t.Errorf("a running report lists no temporary file: %s", list)
	}
	if got := readFile(t, page); got != "mine" {
		t.Errorf("a.html = %q, want the other program's", got)
	}
}
