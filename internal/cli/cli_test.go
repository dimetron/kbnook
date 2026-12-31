package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/cli"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// shell runs command lines against one data directory, opening the store
// anew for each, as separate invocations of the binary do.
type shell struct {
	t     *testing.T
	dir   string
	opens int
}

func newShell(t *testing.T) *shell { return &shell{t: t, dir: t.TempDir()} }

// try runs one command line with stdin, returning stdout, stderr and the error.
func (s *shell) try(stdin string, args ...string) (string, string, error) {
	s.t.Helper()
	var stdout, stderr bytes.Buffer
	err := cli.Run(s.t.Context(), cli.Config{
		Open: func(context.Context) (*notebook.Service, error) {
			s.opens++
			st, err := store.OpenFS(s.dir)
			if err != nil {
				return nil, err
			}
			return notebook.NewService(st), nil
		},
		DefaultNotebook: "mine",
		Actor:           "human:test",
		Version:         "1.2.3",
		Stdin:           strings.NewReader(stdin),
		Stdout:          &stdout,
		Stderr:          &stderr,
	}, args)
	return stdout.String(), stderr.String(), err
}

// run is try for a command that must succeed; it returns stdout.
func (s *shell) run(args ...string) string {
	s.t.Helper()
	out, _, err := s.try("", args...)
	if err != nil {
		s.t.Fatalf("kbnook %s: %v", strings.Join(args, " "), err)
	}
	return out
}

// json runs a command with --json and decodes its output.
func (s *shell) json(args ...string) map[string]any {
	s.t.Helper()
	out := s.run(append(args, "--json")...)
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		s.t.Fatalf("kbnook %s --json printed %q: %v", strings.Join(args, " "), out, err)
	}
	return v
}

func TestNoteLifecycle(t *testing.T) {
	sh := newShell(t)

	out, _, err := sh.try("# Billing\n\nOwned by [Ada](/people/ada.md).\n",
		"note", "write", "services/billing", "--body-file", "-", "--tags", "payments, core", "--summary", "first draft")
	if err != nil || !strings.HasPrefix(out, "created services/billing (version ") {
		t.Fatalf("write from stdin: %q, %v", out, err)
	}
	if got := sh.run("note", "read", "services/billing", "--raw"); got != "# Billing\n\nOwned by [Ada](/people/ada.md).\n" {
		t.Errorf("read --raw = %q, want the body as written", got)
	}

	// Flags may come before or after the ID, and omitted fields are kept.
	if out := sh.run("note", "write", "--status", "draft", "services/billing"); !strings.HasPrefix(out, "updated services/billing") {
		t.Errorf("second write = %q, want an update", out)
	}
	read := sh.json("note", "read", "services/billing")
	if read["title"] != "Billing" || read["status"] != "draft" || read["updated_by"] != "human:test" || len(read["tags"].([]any)) != 2 {
		t.Errorf("after a metadata-only write: %v", read)
	}
	if links := read["links"].([]any); len(links) != 1 || links[0].(map[string]any)["missing"] != true {
		t.Errorf("links = %v, want people/ada flagged missing", read["links"])
	}

	sh.run("note", "write", "people/ada", "--body", "On call for [billing](/services/billing.md).", "--title", "Ada")
	text := sh.run("note", "read", "services/billing")
	for _, want := range []string{"services/billing  Note  draft", "Tags:        core, payments", "Links:       people/ada\n", "Backlinks:   people/ada\n", "\n\n# Billing\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("note read lacks %q:\n%s", want, text)
		}
	}

	sh.run("note", "edit", "services/billing", "--old", "Owned by", "--new", "Run by")
	if _, _, err := sh.try("\nSee the runbook.\n", "note", "edit", "services/billing", "--new-file", "-"); err != nil {
		t.Fatalf("append from stdin: %v", err)
	}
	if got := sh.run("note", "read", "services/billing", "--raw"); !strings.Contains(got, "Run by [Ada]") || !strings.HasSuffix(got, "See the runbook.\n") {
		t.Errorf("after edits: %q", got)
	}

	if got := sh.run("note", "list", "--linked-to", "people/ada"); !strings.HasPrefix(got, "services/billing  Note  draft") {
		t.Errorf("list --linked-to = %q", got)
	}
	if got := sh.run("note", "search", "runbook", "call"); !strings.Contains(got, "services/billing  Billing  (") || !strings.Contains(got, "people/ada  Ada") {
		t.Errorf("search = %q, want both notes with a snippet", got)
	}
	if hits := sh.json("note", "search", "runbook")["hits"].([]any); len(hits) != 1 || hits[0].(map[string]any)["id"] != "services/billing" {
		t.Errorf("search --json hits = %v", hits)
	}

	if got := sh.run("note", "read", "log"); !strings.Contains(got, "first draft (human:test)") {
		t.Errorf("log lacks the summary and actor:\n%s", got)
	}
	if got := sh.run("note", "delete", "people/ada"); got != "deleted people/ada\n" {
		t.Errorf("delete = %q", got)
	}
	if list := sh.json("note", "list")["notes"].([]any); len(list) != 1 {
		t.Errorf("after delete, notes = %v", list)
	}
}

func TestListPaging(t *testing.T) {
	sh := newShell(t)
	for _, id := range []string{"a", "b", "c"} {
		sh.run("note", "write", id, "--body", "x")
	}
	out, hint, err := sh.try("", "note", "list", "--limit", "2")
	if err != nil || strings.Count(out, "\n") != 2 || !strings.Contains(hint, "--cursor 2") {
		t.Fatalf("first page = %q, hint %q, err %v", out, hint, err)
	}
	if out := sh.run("note", "list", "--limit", "2", "--cursor", "2"); !strings.HasPrefix(out, "c ") {
		t.Errorf("second page = %q", out)
	}
	if page := sh.json("note", "list", "--limit", "2"); page["next_cursor"] != "2" {
		t.Errorf("json page = %v, want next_cursor", page)
	}
}

func TestADRs(t *testing.T) {
	sh := newShell(t)
	if out := sh.run("adr", "create", "Use", "SQLite", "--decision", "We use SQLite. It is simple."); !strings.HasPrefix(out, "created adr/0001-use-sqlite ") {
		t.Fatalf("adr create = %q", out)
	}
	if out := sh.run("adr", "update", "1", "accepted", "--summary", "agreed"); out != "adr/0001-use-sqlite is now accepted\n" {
		t.Errorf("adr update = %q", out)
	}
	file := filepath.Join(t.TempDir(), "decision.md")
	if err := os.WriteFile(file, []byte("We use plain files."), 0o600); err != nil {
		t.Fatal(err)
	}
	second := sh.json("adr", "create", "Use files", "--decision-file", file, "--status", "accepted", "--supersedes", "1")
	if second["id"] != "adr/0002-use-files" || second["adr_status"] != "accepted" || second["description"] != "We use plain files." {
		t.Errorf("second ADR = %v", second)
	}
	if out := sh.run("note", "list", "--type", "ADR"); !strings.Contains(out, "adr/0001-use-sqlite  ADR  superseded") || !strings.Contains(out, "adr/0002-use-files   ADR  accepted") {
		t.Errorf("ADR listing:\n%s", out)
	}
}

func TestNotebooks(t *testing.T) {
	sh := newShell(t)
	if out := sh.run("notebook", "create", "team", "--title", "Team wiki"); out != "created notebook team\n" {
		t.Errorf("notebook create = %q", out)
	}
	sh.run("note", "write", "shared", "--notebook", "team", "--body", "for everyone")
	sh.run("note", "write", "private", "--body", "for me")

	if out := sh.run("notebook", "list"); !strings.Contains(out, "* mine") || !strings.Contains(out, "  team  Team wiki") {
		t.Errorf("notebook list:\n%s", out)
	}
	if out := sh.run("note", "list", "--notebook", "team"); !strings.HasPrefix(out, "shared ") || strings.Contains(out, "private") {
		t.Errorf("team notebook lists %q, want only its own note", out)
	}
	if out := sh.run("note", "search", "for", "--notebooks", "mine,team"); !strings.Contains(out, "mine:private  ") || !strings.Contains(out, "team:shared  ") {
		t.Errorf("search over two notebooks:\n%s\nwant both notes, each with its notebook", out)
	}
	if out := sh.run("note", "write", "shared-copy", "--notebook", "team", "--title", "shared", "--body", "again"); !strings.Contains(out, "similar: shared  shared  (") {
		t.Errorf("writing a second note with the same title:\n%s\nwant the first one named as similar", out)
	}
	if got := sh.json("notebook", "list")["default_notebook"]; got != "mine" {
		t.Errorf("default_notebook = %v", got)
	}
}

func TestErrors(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "x")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown group", []string{"notes", "list"}, `unknown command "notes"`},
		{"unknown command", []string{"note", "show", "a"}, `unknown command "note show"`},
		{"group alone", []string{"note"}, "which one"},
		{"missing argument", []string{"note", "read"}, "want <id>"},
		{"extra argument", []string{"note", "read", "a", "b"}, "want <id>"},
		{"unknown flag", []string{"note", "read", "a", "--nope"}, "flag provided but not defined"},
		{"invalid note ID", []string{"note", "read", "Not An ID"}, "invalid id"},
		{"missing note", []string{"note", "read", "nope"}, "kbnook note list"},
		{"missing notebook", []string{"note", "list", "--notebook", "nope"}, "kbnook notebook create"},
		{"existing notebook", []string{"notebook", "create", "mine"}, "mine"},
		{"create-only on an existing note", []string{"note", "write", "a", "--body", "y", "--create-only"}, "a"},
		{"stale version", []string{"note", "write", "a", "--body", "y", "--if-version", "000"}, "read the note again"},
		{"body given twice", []string{"note", "write", "b", "--body", "y", "--body-file", "-"}, "not both"},
		{"unreadable body file", []string{"note", "write", "b", "--body-file", "/nonexistent/x.md"}, "--body-file"},
		{"bad status", []string{"note", "write", "b", "--body", "y", "--status", "done"}, "invalid status"},
		{"bad ADR status", []string{"adr", "update", "1", "superseded"}, "invalid status"},
		{"bad linked-to", []string{"note", "list", "--linked-to", "Not An ID"}, "invalid linked-to"},
		{"delete without an ID", []string{"note", "delete"}, "want <id>"},
		{"delete in an invalid notebook", []string{"note", "delete", "a", "--notebook", "Bad Name"}, "invalid"},
		{"delete invalid ID", []string{"note", "delete", "Not An ID"}, "invalid id"},
		{"delete missing note", []string{"note", "delete", "nope"}, "nope"},
		{"delete in missing notebook", []string{"note", "delete", "a", "--notebook", "nope"}, "kbnook notebook create"},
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

func TestHelpAndVersionNeedNoStorage(t *testing.T) {
	sh := newShell(t)
	if out := sh.run("help"); !strings.Contains(out, "note search <query>") {
		t.Errorf("help = %q", out)
	}
	if out := sh.run("version"); out != "kbnook 1.2.3\n" {
		t.Errorf("version = %q", out)
	}
	out, usage, err := sh.try("", "note", "write", "-h")
	if !errors.Is(err, flag.ErrHelp) || out != "" || !strings.Contains(usage, "Usage: kbnook note write <id> [flags]") || !strings.Contains(usage, "-body-file") {
		t.Errorf("note write -h: stdout %q, stderr %q, err %v", out, usage, err)
	}
	if sh.opens != 0 {
		t.Errorf("help and version opened the store %d times", sh.opens)
	}
}

func TestNoteHistoryAndVersionRead(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "runbook", "--body", "Roll back with kubectl.\n")
	sh.run("note", "write", "runbook", "--body", "Roll back with the pipeline.\n")

	// history lists the replaced content, with when it was replaced.
	if out := sh.run("note", "history", "runbook"); !strings.Contains(out, "replaced") {
		t.Errorf("note history output = %q, want the revision and when it was replaced", out)
	}
	revs := sh.json("note", "history", "runbook")["revisions"].([]any)
	if len(revs) != 1 {
		t.Fatalf("revisions = %v, want one", revs)
	}
	version := revs[0].(map[string]any)["version"].(string)

	// Reading that version returns the old body and says it is history.
	old := sh.json("note", "read", "runbook", "--version", version)
	if old["body"] != "Roll back with kubectl.\n" {
		t.Errorf("body of the revision = %q, want the replaced body", old["body"])
	}
	if old["historical"] != true || old["revisions_total"].(float64) != 1 {
		t.Errorf("historical = %v, revisions_total = %v", old["historical"], old["revisions_total"])
	}
	// The note itself is unchanged by reading a revision.
	if now := sh.run("note", "read", "runbook", "--raw"); now != "Roll back with the pipeline.\n" {
		t.Errorf("note after reading a revision = %q", now)
	}

	// A note that never changed says so rather than printing an empty table.
	if out := sh.run("note", "history", "untouched"); !strings.Contains(out, "no earlier versions") {
		t.Errorf("note history on an unchanged note = %q", out)
	}

	// A delete keeps the content, so a deleted note is still readable by
	// version and its history outlives it.
	sh.run("note", "delete", "runbook")
	if _, _, err := sh.try("", "note", "read", "runbook"); err == nil {
		t.Error("reading a deleted note succeeded, want an error pointing at note history")
	}
	if old := sh.json("note", "read", "runbook", "--version", version); old["body"] != "Roll back with kubectl.\n" {
		t.Errorf("revision of a deleted note = %q, want the body it had", old["body"])
	}
}

func TestNoteReadVersionUnknown(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "one\n")
	_, _, err := sh.try("", "note", "read", "a", "--version", "nope")
	if err == nil {
		t.Fatal("reading an unknown version succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "revision") {
		t.Errorf("error = %v, want it to say there is no such revision", err)
	}
}

func TestNotebookCheck(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "billing", "--body", "Billing retries, see [ada](/people/ada.md).\n")
	sh.run("note", "write", "people/ada", "--body", "Ada owns billing.\n")

	// A notebook the commands wrote checks clean, prints so, and succeeds.
	if out := sh.run("notebook", "check"); !strings.Contains(out, "no problems") {
		t.Errorf("notebook check on a clean notebook = %q", out)
	}

	// A broken link is found, named, and exits nonzero.
	sh.run("note", "write", "broken", "--body", "See [gone](/gone.md).\n")
	out, _, err := sh.try("", "notebook", "check")
	if !errors.Is(err, cli.ErrFoundProblems) {
		t.Fatalf("notebook check on a broken notebook = %v, want ErrFoundProblems", err)
	}
	if !strings.Contains(out, "gone") || !strings.Contains(out, "link") {
		t.Errorf("check output = %q, want the broken link reported", out)
	}

	// --json carries the same findings the tool would report. The command
	// exits nonzero for them, so the JSON is read off a try rather than run.
	out, _, err = sh.try("", "notebook", "check", "--json")
	if !errors.Is(err, cli.ErrFoundProblems) {
		t.Fatalf("notebook check --json = %v, want ErrFoundProblems", err)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("notebook check --json printed %q: %v", out, err)
	}
	problems, _ := v["problems"].([]any)
	if len(problems) == 0 || v["total"].(float64) == 0 {
		t.Fatalf("check --json = %v, want the problems as structured fields", v)
	}
	first, _ := problems[0].(map[string]any)
	if first["kind"] == "" || first["reason"] == "" {
		t.Errorf("problem = %v, want a kind and a reason", first)
	}
}

func TestNotebookCheckFixRepairsTheIndex(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "a", "--body", "body\n")
	// Break the index the way a hand edit would.
	index := filepath.Join(sh.dir, "bundles", "mine", "index.md")
	if err := os.WriteFile(index, []byte("# stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, err := sh.try("", "notebook", "check"); !errors.Is(err, cli.ErrFoundProblems) || !strings.Contains(out, "index") {
		t.Fatalf("check before --fix: %q, %v; want the index reported", out, err)
	}
	if out := sh.run("notebook", "check", "--fix"); !strings.Contains(out, "no problems") {
		t.Errorf("check --fix = %q, want the index repaired and nothing left", out)
	}
}

func TestNotebookEval(t *testing.T) {
	sh := newShell(t)
	sh.run("note", "write", "billing", "--body", "Billing retries a failed charge.\n")
	sh.run("note", "write", "people/ada", "--body", "Ada likes tea.\n")

	good := `[{"kind": "ignored", "query": "failed charge", "want": ["billing"]}, {"query": "kubernetes upgrade", "want": []}]`
	out, _, err := sh.try(good, "notebook", "eval", "-")
	if err != nil || !strings.Contains(out, "mine: 2 of 2 questions pass") || strings.Contains(out, "FAIL") {
		t.Errorf("eval of questions that pass = %q, %v", out, err)
	}

	// One question misses its note and one that should find nothing does not.
	bad := filepath.Join(t.TempDir(), "questions.json")
	if err := os.WriteFile(bad, []byte(`[{"query": "tea", "want": ["billing"]}, {"query": "billing", "want": []}, {"query": "charge", "want": ["billing"]}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err = sh.try("", "notebook", "eval", bad)
	if !errors.Is(err, cli.ErrFoundProblems) {
		t.Errorf("eval of questions that fail = %v, want ErrFoundProblems", err)
	}
	for _, want := range []string{"FAIL  tea", "want  billing", "found people/ada", "want  no note", "1 of 3 questions pass"} {
		if !strings.Contains(out, want) {
			t.Errorf("eval output lacks %q:\n%s", want, out)
		}
	}
	if _, _, err := sh.try("", "notebook", "eval", bad, "--min", "33"); err != nil {
		t.Errorf("eval --min 33 with a third passing = %v, want success", err)
	}

	out, _, _ = sh.try("", "notebook", "eval", bad, "--json")
	var v struct {
		Passed, Total int
		Answers       []struct {
			Query string
			OK    bool
			Place int
			Found []string
		}
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("eval --json printed %q: %v", out, err)
	}
	if v.Passed != 1 || v.Total != 3 || len(v.Answers) != 3 || v.Answers[0].OK || v.Answers[2].Place != 1 {
		t.Errorf("eval --json = %+v, want one of three passing, in the order asked", v)
	}

	for name, tc := range map[string]struct{ in, want string }{
		"a note that is not there": {`[{"query": "x", "want": ["gone"]}]`, "gone"},
		"no want":                  {`[{"query": "x", "wants": ["billing"]}]`, "does not say"},
		"no words":                 {`[{"query": "?", "want": []}]`, "no words"},
		"no questions":             {`[]`, "no questions"},
		"not a list":               {`{"query": "x"}`, "JSON list"},
		"a second list":            {good + good, "more after the list"},
		"text after the list":      {good + "]", "more after the list"},
	} {
		if _, _, err := sh.try(tc.in, "notebook", "eval", "-"); err == nil || errors.Is(err, cli.ErrFoundProblems) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want one saying %q", name, err, tc.want)
		}
	}
	for _, percent := range []string{"-1", "101"} {
		if _, _, err := sh.try(good, "notebook", "eval", "-", "--min", percent); err == nil || errors.Is(err, cli.ErrFoundProblems) || !strings.Contains(err.Error(), "--min") {
			t.Errorf("eval --min %s: error = %v, want one about --min", percent, err)
		}
	}
	if _, _, err := sh.try(good+"\n\n", "notebook", "eval", "-", "--min", "100"); err != nil {
		t.Errorf("eval of a file that ends in blank lines = %v, want success", err)
	}
}
