//go:build !unix && !windows

package store

import "os"

// lockFile does nothing where there is no file locking: conditional writes
// are then safe only within one process.
func lockFile(*os.File) error { return nil }
