package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
)

// failAt returns a store whose named step fails.
func failAt(t *testing.T, step string) *FS {
	t.Helper()
	s, err := OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.fault = func(got string) error {
		if got == step {
			return errors.New("injected " + step)
		}
		return nil
	}
	return s
}

// A failure of the operating system partway through a write fails the write,
// says which step, and leaves neither the object nor a temporary file.
func TestFSWriteStepFailures(t *testing.T) {
	for _, step := range []string{"write", "close", "chmod"} {
		t.Run(step, func(t *testing.T) {
			s := failAt(t, step)
			_, err := s.Put(t.Context(), "n/a.md", []byte("x"), notebook.Cond{})
			if err == nil || !strings.Contains(err.Error(), "injected "+step) || errors.Is(err, notebook.ErrConflict) {
				t.Errorf("Put error = %v, want the %s failure", err, step)
			}
			if _, _, err := s.Get(t.Context(), "n/a.md"); !errors.Is(err, notebook.ErrNotFound) {
				t.Errorf("after a failed write Get error = %v, want ErrNotFound", err)
			}
			entries, _ := os.ReadDir(filepath.Join(s.root, "n"))
			if len(entries) != 0 {
				t.Errorf("a failed write left %d files behind", len(entries))
			}
		})
	}
}

func TestFSLockFailure(t *testing.T) {
	s := failAt(t, "flock")
	_, err := s.Put(t.Context(), "a.md", []byte("x"), notebook.Cond{Absent: true})
	if err == nil || !strings.Contains(err.Error(), "lock store directory") || !strings.Contains(err.Error(), "injected flock") {
		t.Errorf("Put(Absent) error = %v, want the lock failure", err)
	}
	if _, _, err := s.Get(t.Context(), "a.md"); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("a write that could not lock still wrote: %v", err)
	}
}

func TestFSInfoFailureFailsTheListing(t *testing.T) {
	s := failAt(t, "info")
	s.fault = nil
	if _, err := s.Put(t.Context(), "a/b.md", []byte("x"), notebook.Cond{}); err != nil {
		t.Fatal(err)
	}
	s.fault = func(step string) error {
		if step == "info" {
			return errors.New("injected info")
		}
		return nil
	}
	if _, err := s.List(t.Context(), "a/"); err == nil || !strings.Contains(err.Error(), "injected info") {
		t.Errorf("List error = %v, want the info failure", err)
	}
}

// Without a fault hook every step passes.
func TestFSWithoutFaultsFailsNothing(t *testing.T) {
	s, err := OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.fails("write"); err != nil {
		t.Errorf("fails with no hook = %v", err)
	}
}
