// Package store persists kbnook objects, on a local directory or in an S3
// bucket. Both implementations satisfy notebook.Store.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dimetron/kbnook/internal/filelock"
	"github.com/dimetron/kbnook/internal/notebook"
)

// FS stores each object as a file under one root directory, so a notebook is
// a folder of markdown a human can read, edit and put under version control.
// An object's version is a hash of its content, which makes edits made behind
// the server's back visible as a version change.
//
// Conditional writes are atomic between the processes that share the root,
// a server and the commands run beside it: they take a lock file for the
// check and the write, and to delete. A hand edit takes no lock, so an editor saving a file
// at the same instant as a write can still win or lose silently.
type FS struct {
	root string

	mu     sync.Mutex // guards writes to the tree, and hashes
	hashes map[string]fileHash

	// fault, when set, is asked before the steps whose failure the operating
	// system decides (taking the lock, writing, closing and chmod-ing the
	// temporary file, reading file information) and may return an error for
	// the step. It is nil outside tests, which use it to see those failures
	// handled.
	fault func(step string) error
}

// fails reports the injected failure of a step, if any.
func (s *FS) fails(step string) error {
	if s.fault == nil {
		return nil
	}
	return s.fault(step)
}

// fileHash remembers a file's version so List does not reread unchanged files.
type fileHash struct {
	size    int64
	modTime time.Time
	version string
}

// OpenFS returns a store rooted at dir, creating the directory if needed.
func OpenFS(dir string) (*FS, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("open data directory: %w", err)
	}
	return &FS{root: dir, hashes: make(map[string]fileHash)}, nil
}

func (s *FS) path(key string) string {
	return filepath.Join(s.root, filepath.FromSlash(key))
}

func version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// Get implements notebook.Store.
func (s *FS) Get(_ context.Context, key string) ([]byte, string, error) {
	data, err := os.ReadFile(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", fmt.Errorf("get %q: %w", key, notebook.ErrNotFound)
	}
	if err != nil {
		return nil, "", fmt.Errorf("get %q: %w", key, err)
	}
	return data, version(data), nil
}

// Put implements notebook.Store.
func (s *FS) Put(_ context.Context, key string, data []byte, cond notebook.Cond) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := s.path(key)
	if cond.Absent || cond.Version != "" {
		// The check and the write that follows must not interleave with
		// another process using this directory, a command beside a server.
		unlock, err := s.lock()
		if err != nil {
			return "", fmt.Errorf("put %q: %w", key, err)
		}
		defer unlock()
		cur, err := os.ReadFile(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if cond.Version != "" {
				return "", fmt.Errorf("put %q: object is gone: %w", key, notebook.ErrConflict)
			}
		case err != nil:
			return "", fmt.Errorf("put %q: %w", key, err)
		case cond.Absent:
			return "", fmt.Errorf("put %q: already exists: %w", key, notebook.ErrConflict)
		case version(cur) != cond.Version:
			return "", fmt.Errorf("put %q: version changed: %w", key, notebook.ErrConflict)
		}
	}
	if err := s.writeAtomic(path, data, cond.Absent); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("put %q: already exists: %w", key, notebook.ErrConflict)
		}
		return "", fmt.Errorf("put %q: %w", key, err)
	}
	return version(data), nil
}

// lock takes the directory's lock, shared by every process that opens this
// directory as a store, and returns the function that releases it. The lock
// is a hidden file, which List skips. It is advisory and relies on the
// filesystem's locking, which local disks and container volumes provide.
func (s *FS) lock() (func(), error) {
	f, err := os.OpenFile(filepath.Join(s.root, ".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	err = filelock.Lock(f)
	if err == nil {
		err = s.fails("flock")
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("lock store directory: %w", err), f.Close())
	}
	return func() { f.Close() }, nil // closing releases the lock
}

// writeAtomic replaces path with data through a rename, so a reader or a
// crash never sees a half-written file. With create set it instead links
// the finished file into place, which fails with fs.ErrExist if path
// exists: unlike a check before a rename, that holds between processes.
func (s *FS) writeAtomic(path string, data []byte, create bool) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(tmp.Name()))
		}
	}()
	if _, err = tmp.Write(data); err == nil {
		err = s.fails("write")
	}
	if err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err = tmp.Close(); err == nil {
		err = s.fails("close")
	}
	if err != nil {
		return err
	}
	if err = os.Chmod(tmp.Name(), 0o644); err == nil {
		err = s.fails("chmod")
	}
	if err != nil {
		return err
	}
	if create {
		if err = os.Link(tmp.Name(), path); err == nil {
			return os.Remove(tmp.Name())
		}
		if errors.Is(err, fs.ErrExist) {
			return err
		}
		// No hard links here (some network and FAT filesystems): fall back
		// to the rename, which the caller's check guards within a process.
	}
	return os.Rename(tmp.Name(), path)
}

// Delete implements notebook.Store.
func (s *FS) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Another process may be between the check and the write of a Put, which
	// would bring the object back.
	unlock, err := s.lock()
	if err != nil {
		return fmt.Errorf("delete %q: %w", key, err)
	}
	defer unlock()
	if err := os.Remove(s.path(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete %q: %w", key, err)
	}
	delete(s.hashes, key)
	return nil
}

// List implements notebook.Store.
func (s *FS) List(ctx context.Context, prefix string) ([]notebook.Object, error) {
	// Walk from the deepest directory the prefix names; the prefix may end
	// in a partial file name.
	dir := prefix
	if i := strings.LastIndexByte(prefix, '/'); i >= 0 {
		dir = prefix[:i]
	} else {
		dir = ""
	}

	var objects []notebook.Object
	err := filepath.WalkDir(s.path(dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		hidden := strings.HasPrefix(d.Name(), ".")
		if d.IsDir() {
			if hidden {
				return filepath.SkipDir // .git and the like are not ours
			}
			return nil
		}
		if hidden {
			return nil
		}
		rel, _ := filepath.Rel(s.root, path) // path is under the root, so there is always a relative form
		key := filepath.ToSlash(rel)
		if !strings.HasPrefix(key, prefix) {
			return nil
		}
		v, err := s.fileVersion(key, path, d)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // deleted while walking
		}
		if err != nil {
			return err
		}
		objects = append(objects, notebook.Object{Key: key, Version: v})
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list %q: %w", prefix, err)
	}
	slices.SortFunc(objects, func(a, b notebook.Object) int { return strings.Compare(a.Key, b.Key) })
	return objects, nil
}

// fileVersion returns the version of the file at path, hashing it only when
// its size or modification time changed since the last call.
func (s *FS) fileVersion(key, path string, d fs.DirEntry) (string, error) {
	info, err := d.Info()
	if err == nil {
		err = s.fails("info")
	}
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	h, ok := s.hashes[key]
	s.mu.Unlock()
	if ok && h.size == info.Size() && h.modTime.Equal(info.ModTime()) {
		return h.version, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	h = fileHash{size: info.Size(), modTime: info.ModTime(), version: version(data)}
	s.mu.Lock()
	s.hashes[key] = h
	s.mu.Unlock()
	return h.version, nil
}
