package store_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

func openFS(t *testing.T) (*store.FS, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.OpenFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

// skipIfRoot skips a test that relies on file permissions, which root ignores.
func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("file permissions do not bind root")
	}
}

func TestOpenFSNeedsADirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := store.OpenFS(filepath.Join(file, "data"))
	if err == nil || !strings.Contains(err.Error(), "open data directory") {
		t.Errorf("OpenFS under a regular file: error = %v, want one naming the data directory", err)
	}
}

// Failures that are not "missing" are reported as themselves: a key that is
// a directory is not a note, and must not read as ErrNotFound.
func TestFSReportsWhatIsNotAMissingKey(t *testing.T) {
	s, dir := openFS(t)
	ctx := t.Context()
	if err := os.MkdirAll(filepath.Join(dir, "bundles", "n", "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	const key = "bundles/n/dir.md"

	if _, _, err := s.Get(ctx, key); err == nil || errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("Get(directory) error = %v, want a failure that is not ErrNotFound", err)
	}
	// A conditional write must read the current content first; if it cannot,
	// it fails and does not guess.
	if _, err := s.Put(ctx, key, []byte("x"), notebook.Cond{Version: "abc"}); err == nil || errors.Is(err, notebook.ErrConflict) {
		t.Errorf("Put(If version) on a directory error = %v, want a failure that is not ErrConflict", err)
	}
	// An unconditional write cannot replace a directory either.
	if _, err := s.Put(ctx, key, []byte("x"), notebook.Cond{}); err == nil {
		t.Error("Put over a directory succeeded")
	}
	if err := s.Delete(ctx, "bundles/n/zzz.md"); err != nil {
		t.Fatalf("Delete of a missing key: %v", err) // not an error
	}
	if err := os.WriteFile(filepath.Join(dir, "bundles", "n", "dir.md", "inner"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, key); err == nil || !strings.Contains(err.Error(), "delete") {
		t.Errorf("Delete of a non-empty directory error = %v, want a failure", err)
	}
}

func TestFSWriteFailures(t *testing.T) {
	ctx := t.Context()

	t.Run("a parent that is a file", func(t *testing.T) {
		s, dir := openFS(t)
		if err := os.WriteFile(filepath.Join(dir, "bundles"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Put(ctx, "bundles/n/a.md", []byte("x"), notebook.Cond{}); err == nil {
			t.Error("Put under a regular file succeeded")
		}
	})

	t.Run("a directory that cannot be written", func(t *testing.T) {
		skipIfRoot(t)
		s, dir := openFS(t)
		sub := filepath.Join(dir, "ro")
		if err := os.Mkdir(sub, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(sub, 0o755) })
		_, err := s.Put(ctx, "ro/a.md", []byte("x"), notebook.Cond{})
		if err == nil || errors.Is(err, notebook.ErrConflict) {
			t.Errorf("Put into a read-only directory error = %v, want a plain failure", err)
		}
	})

	t.Run("a lock file that cannot be opened", func(t *testing.T) {
		s, dir := openFS(t)
		if err := os.Mkdir(filepath.Join(dir, ".lock"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := s.Put(ctx, "a.md", []byte("x"), notebook.Cond{Absent: true})
		if err == nil || !strings.Contains(err.Error(), "lock") {
			t.Errorf("Put(Absent) with an unusable lock file error = %v, want one naming the lock", err)
		}
		// An unconditional write takes no lock and still works.
		if _, err := s.Put(ctx, "a.md", []byte("x"), notebook.Cond{}); err != nil {
			t.Errorf("unconditional Put: %v", err)
		}
	})
}

func TestFSListFailures(t *testing.T) {
	t.Run("a cancelled context stops the walk", func(t *testing.T) {
		s, _ := openFS(t)
		if _, err := s.Put(t.Context(), "a/b.md", []byte("x"), notebook.Cond{}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := s.List(ctx, "a/"); !errors.Is(err, context.Canceled) {
			t.Errorf("List with a cancelled context error = %v, want context.Canceled", err)
		}
	})

	t.Run("an unreadable directory", func(t *testing.T) {
		skipIfRoot(t)
		s, dir := openFS(t)
		if _, err := s.Put(t.Context(), "a/b.md", []byte("x"), notebook.Cond{}); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "a"), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(filepath.Join(dir, "a"), 0o755) })
		if _, err := s.List(t.Context(), "a/"); err == nil || !strings.Contains(err.Error(), "list") {
			t.Errorf("List of an unreadable directory error = %v, want a failure", err)
		}
	})

	t.Run("an unreadable file", func(t *testing.T) {
		skipIfRoot(t)
		s, dir := openFS(t)
		if _, err := s.Put(t.Context(), "a/b.md", []byte("x"), notebook.Cond{}); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "a", "b.md"), 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(filepath.Join(dir, "a", "b.md"), 0o644) })
		if _, err := s.List(t.Context(), "a/"); err == nil {
			t.Error("List with a file it cannot hash succeeded")
		}
	})

	t.Run("a link to nothing is skipped as deleted", func(t *testing.T) {
		s, dir := openFS(t)
		if err := os.MkdirAll(filepath.Join(dir, "a"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "a", "dangling.md")); err != nil {
			t.Skip("no symlinks here:", err)
		}
		objs, err := s.List(t.Context(), "a/")
		if err != nil || len(objs) != 0 {
			t.Errorf("List = %v, %v; want nothing and no error", objs, err)
		}
	})

	t.Run("a prefix under a directory that does not exist", func(t *testing.T) {
		s, _ := openFS(t)
		if objs, err := s.List(t.Context(), "nope/x"); err != nil || len(objs) != 0 {
			t.Errorf("List = %v, %v; want nothing and no error", objs, err)
		}
	})
}

// A create-only write that loses the race at the last step, here to a link
// that the earlier read of the path cannot see, is a conflict, not a failure.
func TestFSCreateLosingTheLinkIsAConflict(t *testing.T) {
	s, dir := openFS(t)
	// A dangling link reads as "missing" but occupies the name.
	if err := os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "a.md")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	_, err := s.Put(t.Context(), "a.md", []byte("x"), notebook.Cond{Absent: true})
	if !errors.Is(err, notebook.ErrConflict) {
		t.Errorf("Put(Absent) over a name that is taken error = %v, want ErrConflict", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("a failed write left %s behind", e.Name())
		}
	}
}

func TestFSListPrefixes(t *testing.T) {
	s, _ := openFS(t)
	ctx := t.Context()
	for _, k := range []string{"a/b1.md", "a/b2.md", "a/c.md", "top.md"} {
		if _, err := s.Put(ctx, k, []byte(k), notebook.Cond{}); err != nil {
			t.Fatal(err)
		}
	}
	keys := func(prefix string) string {
		t.Helper()
		objs, err := s.List(ctx, prefix)
		if err != nil {
			t.Fatal(err)
		}
		var ks []string
		for _, o := range objs {
			ks = append(ks, o.Key)
		}
		return strings.Join(ks, ",")
	}
	for _, tc := range []struct{ prefix, want string }{
		{"", "a/b1.md,a/b2.md,a/c.md,top.md"},
		{"a/", "a/b1.md,a/b2.md,a/c.md"},
		{"a/b", "a/b1.md,a/b2.md"}, // a partial file name: the sibling c.md is skipped
		{"to", "top.md"},           // no slash: walks from the root
	} {
		if got := keys(tc.prefix); got != tc.want {
			t.Errorf("List(%q) = %q, want %q", tc.prefix, got, tc.want)
		}
	}
	// A second listing of unchanged files reuses their hashes and agrees.
	if first, second := keys(""), keys(""); first != second {
		t.Errorf("repeat listing = %q, then %q", first, second)
	}
}
