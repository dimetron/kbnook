package cli_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dimetron/kbnook/internal/cli"
	"github.com/dimetron/kbnook/internal/filelock"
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

// listCounts counts the listings of a store and calls onList after each.
type listCounts struct {
	notebook.Store
	lists  int
	onList func()
}

func (l *listCounts) List(ctx context.Context, prefix string) ([]notebook.Object, error) {
	objects, err := l.Store.List(ctx, prefix)
	l.lists++
	if l.onList != nil {
		l.onList()
	}
	return objects, err
}

// A report reads the notebook only when it has the directory to itself: read
// before, it could be older than the report it waited for and publish again
// what was deleted since.
func TestNotebookReportReadsAfterItsTurnComes(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &listCounts{Store: fs}
	svc := notebook.NewService(st)
	if _, err := svc.CreateNotebook(t.Context(), "team", "", ""); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	lock, err := os.Create(filepath.Join(dir, ".kbnook-report.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := filelock.Lock(lock); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	st.lists = 0
	cfg := cli.Config{
		Open:   func(context.Context) (*notebook.Service, error) { return svc, nil },
		Stdout: io.Discard, Stderr: io.Discard,
	}
	if err := cli.Run(ctx, cfg, []string{"notebook", "report", "team", "--out", dir}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want the context's", err)
	}
	if st.lists != 0 {
		t.Errorf("the report listed the notes %d times while it waited", st.lists)
	}
}

// A report lists the notebook once, however many notes it has, and stops when
// it is interrupted.
func TestNotebookReportListsOnceAndStops(t *testing.T) {
	fs, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &listCounts{Store: fs}
	svc := notebook.NewService(st)
	if _, err := svc.CreateNotebook(t.Context(), "team", "", ""); err != nil {
		t.Fatal(err)
	}
	for i := range 101 { // more than one page of ListNotes
		if _, _, err := svc.WriteNote(t.Context(), "team", notebook.WriteParams{ID: notebook.NoteID(fmt.Sprintf("n%d", i)), Body: new("text")}); err != nil {
			t.Fatal(err)
		}
	}
	cfg := cli.Config{Open: func(context.Context) (*notebook.Service, error) { return svc, nil }}
	st.lists = 0
	if out, _, err := tryWith(t, cfg, "notebook", "report", "team", "--out", t.TempDir()); err != nil || !strings.Contains(out, "102 pages for 101 notes") {
		t.Fatalf("report = %q, %v", out, err)
	}
	if st.lists != 1 {
		t.Errorf("a report of 101 notes listed the store %d times, want once", st.lists)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st.onList = cancel
	dir := t.TempDir()
	cfg.Stdout, cfg.Stderr = io.Discard, io.Discard
	if err := cli.Run(ctx, cfg, []string{"notebook", "report", "team", "--out", dir}); !errors.Is(err, context.Canceled) {
		t.Errorf("a report canceled after the listing = %v, want context.Canceled", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != ".kbnook-report.lock" {
		t.Errorf("a canceled report left %v, %v", files, err)
	}
}
