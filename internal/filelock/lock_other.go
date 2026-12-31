//go:build !unix && !windows

package filelock

import "os"

// Lock does nothing where there is no file locking: conditional writes
// are then safe only within one process.
func Lock(*os.File) error { return nil }
