package notebook

import (
	"context"
	"errors"
)

// Sentinel errors returned by the Service and by every Store implementation.
var (
	// ErrNotFound reports that a notebook, note or stored object does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict reports that a write lost a race: the object already exists,
	// or its version is no longer the one the caller read.
	ErrConflict = errors.New("conflict")
)

// Object describes one stored blob.
type Object struct {
	Key     string
	Version string // opaque; changes whenever the content changes
}

// Cond is the precondition of a Put. The zero value writes unconditionally.
type Cond struct {
	Absent  bool   // the key must not exist yet
	Version string // if non-empty, the key must currently have this version
}

// Store is the persistence the domain needs: a flat key space of versioned
// blobs. Keys are slash-separated and already validated by the domain.
// Implementations must be safe for concurrent use.
type Store interface {
	// Get returns the content and version of key, or ErrNotFound.
	Get(ctx context.Context, key string) (data []byte, version string, err error)
	// Put writes data under key and returns its new version. It returns
	// ErrConflict when cond does not hold.
	Put(ctx context.Context, key string, data []byte, cond Cond) (version string, err error)
	// Delete removes key. Deleting a key that does not exist is not an error.
	Delete(ctx context.Context, key string) error
	// List returns every object whose key starts with prefix, sorted by key.
	List(ctx context.Context, prefix string) ([]Object, error)
}
