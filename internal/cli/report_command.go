package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/dimetron/kbnook/internal/notebook"
)

// notebookReport is the command behind 'kbnook notebook report': it writes
// a notebook as a static HTML site, one page per note, and prints where it
// went.
func (a *app) notebookReport(ctx context.Context, args []string) error {
	f := a.flags("notebook report", "<id>", "Write a notebook as a static HTML site: an index page and one page per note,\nwith markdown rendered and links between notes rewritten to the pages of the\nnotes they name. The report opens from the filesystem, with no server.\n\nA note in a subdirectory gets a page in the same place, so links to it keep\nworking. The next report to the same directory replaces the pages of this one\nand removes those of deleted notes. It never touches another file: if a page\nwould replace one, nothing is written. HTML a note carries is cleaned: no script, no\nhandler and no javascript: link reaches the page.", false)
	out := f.String("out", "", "directory to write the report to (required)")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	if *out == "" {
		return &notebook.ValidationError{Field: "out", Reason: "is required: pass --out <dir> to say where the report goes"}
	}
	id, err := notebook.ParseNotebookID(pos[0])
	if err != nil {
		return err
	}
	// Not open, which creates the default notebook: a report of a notebook
	// that does not exist is ErrNotFound, not an empty site.
	svc, err := a.service(ctx)
	if err != nil {
		return err
	}
	site, err := writeReport(ctx, svc, id, *out)
	if err != nil {
		return err
	}
	result := reportView{Notebook: string(id), Out: *out, Pages: len(site.Files), Notes: len(site.Notes)}
	return a.emit(f.json, result, func(w io.Writer) {
		fmt.Fprintf(w, "wrote %d pages for %d notes to %s\n", result.Pages, result.Notes, result.Out)
	})
}

// reportView is what 'notebook report --json' prints.
type reportView struct {
	Notebook string `json:"notebook"`
	Out      string `json:"out"`
	Pages    int    `json:"pages"`
	Notes    int    `json:"notes"`
}
