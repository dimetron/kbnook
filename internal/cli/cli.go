// Package cli runs kbnook's operations as shell commands, for people and
// scripts that have a terminal and no MCP client. Each command mirrors one
// MCP tool and calls the same notebook.Service, so both surfaces apply the
// same rules.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/dimetron/kbnook/internal/notebook"
)

// ErrFoundProblems ends a check that found problems: the command has already
// printed them, so the caller exits nonzero without reporting the failure a
// second time.
var ErrFoundProblems = errors.New("problems found")

// Config is what the commands need from main.
type Config struct {
	// Open returns the service. It is called at most once, and only by
	// commands that touch notebooks, so "help" and "version" need no storage.
	Open func(context.Context) (*notebook.Service, error)
	// DefaultNotebook is the notebook commands use without --notebook. It is
	// created on first use.
	DefaultNotebook notebook.NotebookID
	// Actor is recorded as the author of changes, in OKF's actor form.
	Actor string
	// Version is printed by "version".
	Version string

	Stdin  io.Reader
	Stdout io.Writer // results
	Stderr io.Writer // usage and paging hints
}

const usage = `Usage: kbnook [flags] <command> [arguments]

Commands:
  serve                     serve MCP on stdio, or on HTTP with --http (the default command)

  notebook list             list the notebooks
  notebook create <id>      create an empty notebook
  notebook check            report broken links, bad frontmatter, gaps; --fix repairs the index
  notebook eval <file>      ask a list of questions and report those that miss their note
  notebook report <id>      write the notebook as a static HTML site, one page per note

  note write <id>           create a note or replace an existing one
  note read <id>            print a note, its links and backlinks; "index" and "log" are special
  note edit <id>            replace text in a note's body, or append to it
  note list                 list notes by prefix, type or tag, or the notes linking to one
  note search <query>       full-text search
  note delete <id>          delete a note
  note history <id>         list the earlier versions of a note that are kept

  adr create <title>        record an architecture decision as the next numbered ADR
  adr update <adr> <status> change an ADR's status

  version                   print the version
  help                      print this text

Flags that say where notebooks live (--data, --notebook, --s3-*) go before the
command; "kbnook -h" lists them. Every command takes -h for its own flags and
--json for machine-readable output.
`

type app struct {
	Config
	svc *notebook.Service
}

// Run executes one command line, without the program name and global flags.
func Run(ctx context.Context, cfg Config, args []string) error {
	a := &app{Config: cfg}
	if len(args) == 0 {
		args = []string{"help"}
	}
	switch args[0] {
	case "help", "-h", "--help":
		_, err := io.WriteString(a.Stdout, usage)
		return err
	case "version":
		_, err := fmt.Fprintln(a.Stdout, "kbnook", a.Version)
		return err
	}

	groups := map[string]map[string]func(context.Context, []string) error{
		"notebook": {
			"list": a.notebookList, "create": a.notebookCreate,
			"check": a.notebookCheck, "eval": a.notebookEval, "report": a.notebookReport,
		},
		"note": {
			"write": a.noteWrite, "read": a.noteRead, "edit": a.noteEdit,
			"list": a.noteList, "search": a.noteSearch, "delete": a.noteDelete,
			"history": a.noteHistory,
		},
		"adr": {"create": a.adrCreate, "update": a.adrUpdate},
	}
	group, ok := groups[args[0]]
	if !ok {
		return fmt.Errorf("unknown command %q; run 'kbnook help'", args[0])
	}
	if len(args) < 2 {
		return fmt.Errorf("%s: which one? run 'kbnook help'", args[0])
	}
	run, ok := group[args[1]]
	if !ok {
		return fmt.Errorf("unknown command \"%s %s\"; run 'kbnook help'", args[0], args[1])
	}
	return explain(run(ctx, args[2:]))
}

// explain rewords a domain error for the person at the terminal.
func explain(err error) error {
	if ve, ok := errors.AsType[*notebook.ValidationError](err); ok {
		return fmt.Errorf("invalid %s: %s", ve.Field, ve.Reason)
	}
	isNotebook := err != nil && strings.HasPrefix(err.Error(), "notebook ")
	switch {
	case errors.Is(err, notebook.ErrNotFound) && isNotebook:
		return fmt.Errorf("%v; 'kbnook notebook list' shows the notebooks, 'kbnook notebook create' makes one", err)
	case errors.Is(err, notebook.ErrNotFound):
		return fmt.Errorf("%v; 'kbnook note list' or 'kbnook note search' finds the right ID", err)
	case errors.Is(err, notebook.ErrConflict) && !isNotebook:
		return fmt.Errorf("%v; read the note again and retry", err)
	}
	return err
}

// flags is one command's flag set, with the flags every command shares.
type flags struct {
	*flag.FlagSet
	name     string
	args     string
	notebook string
	json     bool
}

// flags starts a command's flag set. args is the usage text of its
// positional arguments. perNotebook adds --notebook.
func (a *app) flags(name, args, summary string, perNotebook bool) *flags {
	f := &flags{FlagSet: flag.NewFlagSet(name, flag.ContinueOnError), name: name, args: args}
	f.SetOutput(a.Stderr)
	f.BoolVar(&f.json, "json", false, "print the result as JSON, in the shape of the matching MCP tool's result")
	if perNotebook {
		f.StringVar(&f.notebook, "notebook", "", fmt.Sprintf("notebook to work on (default %q, from the global --notebook)", a.DefaultNotebook))
	}
	f.Usage = func() {
		fmt.Fprintf(a.Stderr, "Usage: kbnook %s %s [flags]\n\n%s\n\nFlags:\n", name, args, summary)
		f.PrintDefaults()
	}
	return f
}

// parse reads flags and positional arguments in any order, so that
// "note read --json x" and "note read x --json" mean the same, and checks
// that there are between min and max positionals (max < 0: no limit).
func (f *flags) parse(args []string, min, max int) ([]string, error) {
	var pos []string
	for {
		if err := f.Parse(args); err != nil {
			return nil, err
		}
		if f.NArg() == 0 {
			break
		}
		pos, args = append(pos, f.Arg(0)), f.Args()[1:]
	}
	if len(pos) < min || (max >= 0 && len(pos) > max) {
		return nil, fmt.Errorf("%s: want %s; see 'kbnook %s -h'", f.name, f.args, f.name)
	}
	return pos, nil
}

// service returns the service, opening the store on first use.
func (a *app) service(ctx context.Context) (*notebook.Service, error) {
	if a.svc == nil {
		svc, err := a.Open(ctx)
		if err != nil {
			return nil, err
		}
		a.svc = svc
	}
	return a.svc, nil
}

// open returns the service and the notebook a command works on. The default
// notebook is created on first use; any other must exist.
func (a *app) open(ctx context.Context, name string) (*notebook.Service, notebook.NotebookID, error) {
	if _, err := a.service(ctx); err != nil {
		return nil, "", err
	}
	if name == "" || name == string(a.DefaultNotebook) {
		_, err := a.svc.EnsureNotebook(ctx, a.DefaultNotebook)
		return a.svc, a.DefaultNotebook, err
	}
	nb, err := notebook.ParseNotebookID(name)
	return a.svc, nb, err
}

func (a *app) change(summary string) notebook.Change {
	return notebook.Change{Actor: a.Actor, Summary: summary}
}

// emit prints a result: v as JSON, or else whatever text writes.
func (a *app) emit(asJSON bool, v any, text func(w io.Writer)) error {
	if !asJSON {
		text(a.Stdout)
		return nil
	}
	enc := json.NewEncoder(a.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// more tells a person how to get the next page. JSON carries next_cursor.
func (a *app) more(asJSON bool, cursor string) {
	if cursor != "" && !asJSON {
		fmt.Fprintf(a.Stderr, "more: repeat with --cursor %s\n", cursor)
	}
}

// text resolves an argument that can be given inline or as a file, where
// the file "-" is standard input.
func (a *app) text(flagName, inline, file string) (string, error) {
	switch {
	case file == "":
		return inline, nil
	case inline != "":
		return "", fmt.Errorf("give --%s or --%s-file, not both", flagName, flagName)
	case file == "-":
		data, err := io.ReadAll(a.Stdin)
		if err != nil {
			return "", fmt.Errorf("reading standard input: %w", err)
		}
		return string(data), nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("reading --%s-file: %w", flagName, err)
	}
	return string(data), nil
}

// list splits a comma-separated flag value, dropping empty items.
func list(s string) []string {
	var out []string
	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
