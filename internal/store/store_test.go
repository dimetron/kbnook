package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

func TestFS(t *testing.T) {
	s, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatalf("open fs store: %v", err)
	}
	testStore(t, s)
}

// TestS3 runs the same contract against a real S3-compatible service. It is
// skipped unless KBNOOK_TEST_S3_BUCKET names a bucket to use, for example
// on a local MinIO (see the README).
func TestS3(t *testing.T) {
	bucket := os.Getenv("KBNOOK_TEST_S3_BUCKET")
	if bucket == "" {
		t.Skip("KBNOOK_TEST_S3_BUCKET not set")
	}
	s, err := store.OpenS3(t.Context(), store.S3Config{
		Bucket:    bucket,
		Prefix:    "test-" + t.Name() + "-" + filepath.Base(t.TempDir()) + "/",
		Endpoint:  os.Getenv("AWS_ENDPOINT_URL_S3"),
		Region:    os.Getenv("AWS_REGION"),
		AccessKey: os.Getenv("AWS_ACCESS_KEY_ID"),
		SecretKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
	})
	if err != nil {
		t.Fatalf("open s3 store: %v", err)
	}
	testStore(t, s)
}

// testStore checks the notebook.Store contract.
func testStore(t *testing.T, s notebook.Store) {
	ctx := t.Context()

	t.Run("get missing key is ErrNotFound", func(t *testing.T) {
		if _, _, err := s.Get(ctx, "a/missing.md"); !errors.Is(err, notebook.ErrNotFound) {
			t.Errorf("Get(missing) error = %v, want ErrNotFound", err)
		}
	})

	t.Run("put then get round-trips content and version", func(t *testing.T) {
		v, err := s.Put(ctx, "a/one.md", []byte("one"), notebook.Cond{})
		if err != nil {
			t.Fatalf("Put: %v", err)
		}
		data, got, err := s.Get(ctx, "a/one.md")
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if string(data) != "one" || got != v || v == "" {
			t.Errorf("Get = %q version %q, want \"one\" version %q (non-empty)", data, got, v)
		}
	})

	t.Run("conditional put", func(t *testing.T) {
		v1, err := s.Put(ctx, "a/cond.md", []byte("1"), notebook.Cond{Absent: true})
		if err != nil {
			t.Fatalf("Put(Absent) on a new key: %v", err)
		}
		if _, err := s.Put(ctx, "a/cond.md", []byte("x"), notebook.Cond{Absent: true}); !errors.Is(err, notebook.ErrConflict) {
			t.Errorf("Put(Absent) on an existing key: error = %v, want ErrConflict", err)
		}
		v2, err := s.Put(ctx, "a/cond.md", []byte("2"), notebook.Cond{Version: v1})
		if err != nil {
			t.Fatalf("Put(Version: current): %v", err)
		}
		if v2 == v1 {
			t.Errorf("version did not change with the content: %q", v2)
		}
		if _, err := s.Put(ctx, "a/cond.md", []byte("3"), notebook.Cond{Version: v1}); !errors.Is(err, notebook.ErrConflict) {
			t.Errorf("Put(Version: stale): error = %v, want ErrConflict", err)
		}
		if _, err := s.Put(ctx, "a/gone.md", []byte("3"), notebook.Cond{Version: v1}); !errors.Is(err, notebook.ErrConflict) {
			t.Errorf("Put(Version) on a missing key: error = %v, want ErrConflict", err)
		}
		if data, _, _ := s.Get(ctx, "a/cond.md"); string(data) != "2" {
			t.Errorf("content after rejected writes = %q, want \"2\"", data)
		}
	})

	t.Run("list filters by prefix, sorts, and reports versions", func(t *testing.T) {
		v, err := s.Put(ctx, "b/z.md", []byte("z"), notebook.Cond{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Put(ctx, "b/sub/a.md", []byte("a"), notebook.Cond{}); err != nil {
			t.Fatal(err)
		}
		objects, err := s.List(ctx, "b/")
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		want := []string{"b/sub/a.md", "b/z.md"}
		var keys []string
		for _, o := range objects {
			keys = append(keys, o.Key)
		}
		if !slices.Equal(keys, want) {
			t.Fatalf("List(b/) keys = %v, want %v", keys, want)
		}
		if objects[1].Version != v {
			t.Errorf("List version of b/z.md = %q, want the Put version %q", objects[1].Version, v)
		}
		if objects, err := s.List(ctx, "nothing/"); err != nil || len(objects) != 0 {
			t.Errorf("List(empty prefix) = %v, %v; want no objects and no error", objects, err)
		}
	})

	t.Run("delete removes, and is quiet about a missing key", func(t *testing.T) {
		if _, err := s.Put(ctx, "c/del.md", []byte("x"), notebook.Cond{}); err != nil {
			t.Fatal(err)
		}
		if err := s.Delete(ctx, "c/del.md"); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, _, err := s.Get(ctx, "c/del.md"); !errors.Is(err, notebook.ErrNotFound) {
			t.Errorf("Get after Delete: error = %v, want ErrNotFound", err)
		}
		if err := s.Delete(ctx, "c/del.md"); err != nil {
			t.Errorf("Delete of a missing key: %v, want nil", err)
		}
	})
}

func TestFSSeesEditsMadeOutsideTheServer(t *testing.T) {
	dir := t.TempDir()
	s, err := store.OpenFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	v1, err := s.Put(ctx, "n/a.md", []byte("before"), notebook.Cond{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(ctx, "n/"); err != nil { // primes the hash cache
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "n", "a.md"), []byte("after, by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	objects, err := s.List(ctx, "n/")
	if err != nil || len(objects) != 1 {
		t.Fatalf("List = %v, %v", objects, err)
	}
	if objects[0].Version == v1 {
		t.Errorf("version unchanged after the file was edited by hand")
	}
	if _, err := s.Put(ctx, "n/a.md", []byte("stale write"), notebook.Cond{Version: v1}); !errors.Is(err, notebook.ErrConflict) {
		t.Errorf("Put with the pre-edit version: error = %v, want ErrConflict", err)
	}
}

// A data directory kept under version control must not have its .git
// directory listed, or even read.
func TestFSListSkipsHiddenFilesAndDirectories(t *testing.T) {
	dir := t.TempDir()
	s, err := store.OpenFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Put(t.Context(), "n/a.md", []byte("a"), notebook.Cond{}); err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{"n/.git/objects/note.md", "n/.draft.md"} {
		path := filepath.Join(dir, filepath.FromSlash(hidden))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	objects, err := s.List(t.Context(), "n/")
	if err != nil || len(objects) != 1 || objects[0].Key != "n/a.md" {
		t.Errorf("List = %v, %v; want only n/a.md", objects, err)
	}
}
