package cli_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/cli"
	"github.com/dimetron/kbnook/internal/notebook"
)

// tryWith runs a command line with a custom Config, for failures a real
// directory cannot provoke: a store that will not open, a stdin that fails.
func tryWith(t *testing.T, cfg cli.Config, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	cfg.DefaultNotebook = "mine"
	cfg.Stdin = strings.NewReader("")
	cfg.Stdout, cfg.Stderr = &out, &errb
	err = cli.Run(t.Context(), cfg, args)
	return out.String(), errb.String(), err
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("pipe broke") }

func TestRunWithoutArgumentsPrintsHelp(t *testing.T) {
	out, _, err := tryWith(t, cli.Config{}, nil...)
	if err != nil || !strings.Contains(out, "Usage: kbnook") {
		t.Errorf("no arguments: %q, %v; want the usage text", out, err)
	}
}

func TestStoreThatWillNotOpen(t *testing.T) {
	cfg := cli.Config{Open: func(context.Context) (*notebook.Service, error) {
		return nil, errors.New("disk on fire")
	}}
	for _, args := range [][]string{
		{"notebook", "list"},
		{"notebook", "create", "team"},
		{"note", "write", "a", "--body", "x"},
		{"note", "read", "a"},
		{"note", "edit", "a", "--new", "x"},
		{"note", "list"},
		{"note", "search", "x"},
		{"note", "search", "x", "--notebooks", "mine,team"},
		{"note", "delete", "a"},
		{"adr", "create", "Title"},
		{"adr", "update", "1", "accepted"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, _, err := tryWith(t, cfg, args...)
			if err == nil || !strings.Contains(err.Error(), "disk on fire") || out != "" {
				t.Errorf("stdout %q, error %v; want the open error and no output", out, err)
			}
		})
	}
}

func TestStdinReadFailure(t *testing.T) {
	cfg := cli.Config{Open: func(ctx context.Context) (*notebook.Service, error) {
		t.Fatal("the store was opened before the arguments were checked")
		return nil, nil
	}}
	var out, errb bytes.Buffer
	cfg.DefaultNotebook, cfg.Stdin, cfg.Stdout, cfg.Stderr = "mine", failingReader{}, &out, &errb
	err := cli.Run(t.Context(), cfg, []string{"note", "write", "a", "--body-file", "-"})
	if err == nil || !strings.Contains(err.Error(), "reading standard input: pipe broke") {
		t.Errorf("error = %v, want the stdin failure named", err)
	}
}

// Every command checks its positional arguments and flags before touching
// storage, and says which form it wants.
func TestArgumentErrors(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "x")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"notebook list with an argument", []string{"notebook", "list", "extra"}, "kbnook notebook list -h"},
		{"notebook create without an ID", []string{"notebook", "create"}, "want <id>"},
		{"notebook create with an invalid ID", []string{"notebook", "create", "Bad Name"}, "invalid"},
		{"note write without an ID", []string{"note", "write"}, "want <id>"},
		{"note write with an invalid ID", []string{"note", "write", "Not An ID", "--body", "x"}, "invalid id"},
		{"note write with a bad stale-after", []string{"note", "write", "s", "--body", "x", "--stale-after", "soonish"}, "stale_after"},
		{"note write in a missing notebook", []string{"note", "write", "s", "--body", "x", "--notebook", "nope"}, "kbnook notebook create"},
		{"note write in an invalid notebook", []string{"note", "write", "s", "--body", "x", "--notebook", "Bad Name"}, "invalid"},
		{"note read with an invalid notebook", []string{"note", "read", "a", "--notebook", "Bad Name"}, "invalid"},
		{"note edit without an ID", []string{"note", "edit"}, "want <id>"},
		{"note edit given text twice", []string{"note", "edit", "a", "--new", "x", "--new-file", "-"}, "not both"},
		{"note edit with an invalid ID", []string{"note", "edit", "Not An ID", "--new", "x"}, "invalid id"},
		{"note edit in a missing notebook", []string{"note", "edit", "a", "--new", "x", "--notebook", "nope"}, "kbnook notebook create"},
		{"note edit of a missing note", []string{"note", "edit", "nope", "--new", "x"}, "kbnook note list"},
		{"note edit of text that is not there", []string{"note", "edit", "a", "--old", "absent", "--new", "x"}, "does not occur"},
		{"note list with an argument", []string{"note", "list", "extra"}, "kbnook note list -h"},
		{"note search without a query", []string{"note", "search"}, "want <query>"},
		{"note search in a missing notebook", []string{"note", "search", "x", "--notebook", "nope"}, "kbnook notebook create"},
		{"note search with both notebook flags", []string{"note", "search", "x", "--notebook", "mine", "--notebooks", "mine"}, "pass one of them"},
		{"note search over a missing notebook", []string{"note", "search", "x", "--notebooks", "mine,nope"}, "kbnook notebook create"},
		{"note delete in a missing notebook", []string{"note", "delete", "a", "--notebook", "nope"}, "kbnook notebook create"},
		{"adr create without a title", []string{"adr", "create"}, "want <title>"},
		{"adr create given the decision twice", []string{"adr", "create", "T", "--decision", "x", "--decision-file", "-"}, "not both"},
		{"adr create with a bad status", []string{"adr", "create", "T", "--decision", "d", "--status", "maybe"}, "invalid status"},
		{"adr create in a missing notebook", []string{"adr", "create", "T", "--decision", "d", "--notebook", "nope"}, "kbnook notebook create"},
		{"adr create with a missing supersedes", []string{"adr", "create", "T", "--decision", "d", "--supersedes", "9"}, "9"},
		{"adr update with one argument", []string{"adr", "update", "1"}, "want <adr> <status>"},
		{"adr update in a missing notebook", []string{"adr", "update", "1", "accepted", "--notebook", "nope"}, "kbnook notebook create"},
		{"adr update of a missing ADR", []string{"adr", "update", "7", "accepted"}, "7"},
		{"notebook list with a bad cursor", []string{"notebook", "list", "--cursor", "zzz"}, "cursor"},
		{"note list with a bad cursor", []string{"note", "list", "--cursor", "zzz"}, "cursor"},
		{"note search with a bad cursor", []string{"note", "search", "a", "--cursor", "zzz"}, "cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := sh.try("", tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
			if out != "" {
				t.Errorf("a failed command printed %q to stdout", out)
			}
		})
	}
}

func TestStaleNotesAreFlagged(t *testing.T) {
	sh := newShell(t)
	// No trailing newline in the body: reading must still end the last line.
	sh.run("note", "write", "old", "--body", "# Old\n\nno newline at the end", "--stale-after", "2020-01-01")
	got := sh.json("note", "read", "old")
	if got["stale"] != true || got["stale_after"] != "2020-01-01T00:00:00Z" {
		t.Errorf("stale_after 2020-01-01: stale %v, stale_after %v", got["stale"], got["stale_after"])
	}
	text := sh.run("note", "read", "old")
	for _, want := range []string{"old  Note  stable (stale)\n", "Stale after: 2020-01-01T00:00:00Z\n", "\nno newline at the end\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("note read lacks %q:\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "no newline at the end\n") {
		t.Errorf("note read ends %q, want a final newline added", text[len(text)-10:])
	}
	if list := sh.run("note", "list"); !strings.Contains(list, "old  Note  stable (stale)") {
		t.Errorf("note list = %q, want the stale flag", list)
	}

	sh.run("note", "write", "old", "--stale-after", "never")
	if got := sh.json("note", "read", "old"); got["stale"] != false || got["stale_after"] != nil {
		t.Errorf("stale-after never: %v, want the expiry cleared", got)
	}
}

func TestSearchPagingAndHints(t *testing.T) {
	sh := newShell(t)
	for _, id := range []string{"a", "b", "c"} {
		sh.run("note", "write", id, "--body", "lantern oil")
	}
	_, hint, err := sh.try("", "note", "search", "lantern", "--limit", "2")
	if err != nil || !strings.Contains(hint, "more: repeat with --cursor 2") {
		t.Errorf("search page one: hint %q, err %v", hint, err)
	}
	_, hint, _ = sh.try("", "note", "search", "lantern", "--limit", "2", "--json")
	if hint != "" {
		t.Errorf("--json search printed hint %q; JSON carries next_cursor", hint)
	}
	if page := sh.json("note", "search", "lantern", "--limit", "2", "--cursor", "2")["hits"].([]any); len(page) != 1 {
		t.Errorf("second page has %d hits, want 1", len(page))
	}
}

func TestNotebookListPaging(t *testing.T) {
	sh := newShell(t)
	sh.run("notebook", "create", "team")
	sh.run("notebook", "create", "ops")
	out, hint, err := sh.try("", "notebook", "list", "--limit", "2")
	if err != nil || strings.Count(out, "\n") != 2 || !strings.Contains(hint, "more: repeat with --cursor 2") {
		t.Fatalf("first page = %q, hint %q, err %v", out, hint, err)
	}
	if rest := sh.run("notebook", "list", "--limit", "2", "--cursor", "2"); !strings.Contains(rest, "team") {
		t.Errorf("second page = %q, want the last notebook", rest)
	}
}

func TestNoteWriteJSONAndSimilar(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--title", "Quarterly roadmap", "--body", "planning the roadmap")
	got := sh.json("note", "write", "b", "--title", "Quarterly roadmap", "--body", "planning the roadmap again", "--type", "Playbook", "--description", "d")
	similar, _ := got["similar"].([]any)
	if got["created"] != true || got["type"] != "Playbook" || got["description"] != "d" || len(similar) != 1 || similar[0].(map[string]any)["id"] != "a" {
		t.Errorf("create --json = %v, want created, typed, and a as similar", got)
	}
}

func TestNoteReadIndexAndLog(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "x")
	got := sh.json("note", "read", "index")
	if got["links_total"] != float64(0) || len(got["links"].([]any)) != 0 || len(got["backlinks"].([]any)) != 0 {
		t.Errorf("index read: %v, want no graph", got)
	}
	if out := sh.run("note", "read", "index"); !strings.Contains(out, "a") {
		t.Errorf("index = %q, want it to list note a", out)
	}
}

func TestADRCreateStatusAndSupersedes(t *testing.T) {
	sh := newShell(t)
	got := sh.json("adr", "create", "Pick a store", "--decision", "none", "--status", "rejected", "--context", "why", "--consequences", "so")
	if got["adr_status"] != "rejected" {
		t.Errorf("adr create --status rejected: %v", got)
	}
	body := sh.run("note", "read", "adr/0001-pick-a-store", "--raw")
	for _, want := range []string{"why", "so"} {
		if !strings.Contains(body, want) {
			t.Errorf("ADR body lacks %q:\n%s", want, body)
		}
	}
}

func TestNoteReadShowsMissingLinksAndEmptiedBodies(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "hub", "--body", "See [ghost](/ghost.md) and [real](/real.md).")
	sh.run("note", "write", "real", "--body", "x")
	text := sh.run("note", "read", "hub")
	if !strings.Contains(text, "Links:       ghost (missing), real\n") {
		t.Errorf("note read:\n%s\nwant the dangling link marked (missing)", text)
	}

	// A note whose body was emptied still prints its header and ends cleanly.
	sh.run("note", "edit", "real", "--old", "x\n", "--new", "")
	text = sh.run("note", "read", "real")
	if !strings.HasPrefix(text, "real  Note  stable\n") || !strings.Contains(text, "Backlinks:   hub\n\n") || !strings.HasSuffix(text, "\n") {
		t.Errorf("empty note prints %q", text)
	}
}
