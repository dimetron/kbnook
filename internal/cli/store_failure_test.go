package cli_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dimetron/kbnook/internal/cli"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// listFails makes every List fail once set; reads and writes still work.
type listFails struct {
	notebook.Store
	fail atomic.Bool
}

func (l *listFails) List(ctx context.Context, prefix string) ([]notebook.Object, error) {
	if l.fail.Load() {
		return nil, errors.New("disk on fire")
	}
	return l.Store.List(ctx, prefix)
}

func TestCommandsWhenListingFails(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &listFails{Store: fs}
	cfg := cli.Config{Open: func(context.Context) (*notebook.Service, error) { return notebook.NewService(st), nil }}
	if _, _, err := tryWith(t, cfg, "note", "write", "a", "--body", "one"); err != nil {
		t.Fatal(err)
	}
	st.fail.Store(true)

	// The note is saved; only the hint about similar notes is lost, and the
	// command says so on stderr without failing.
	out, errOut, err := tryWith(t, cfg, "note", "write", "b", "--body", "two")
	if err != nil || !strings.Contains(out, "b") || !strings.Contains(errOut, "looking for similar notes: ") {
		t.Errorf("write with listing down: stdout %q, stderr %q, error %v; want success and a warning", out, errOut, err)
	}
	// Reading needs the note's links, which come from a listing.
	if out, _, err := tryWith(t, cfg, "note", "read", "a"); err == nil || !strings.Contains(err.Error(), "disk on fire") || out != "" {
		t.Errorf("read with listing down: stdout %q, error %v; want the failure and no output", out, err)
	}
}
