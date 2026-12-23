// Package disk holds what Studio needs from the file system beyond the standard library: the lock on a data
// folder, the free space of a volume and writing a folder's entries through to disk.
package disk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// LockName is the file in a data folder that Studio, `backup` and `restore` lock. It stays there; only the
// lock on it, which the system releases when the process ends, means anything.
const LockName = "studio.lock"

// ErrLocked says another process holds the data folder.
var ErrLocked = errors.New("the data folder is in use by another audiobook (a running Studio, backup or restore)")

// Lock takes the data folder dir for this process without waiting. The release is safe to call once.
func Lock(dir string) (release func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, LockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", dir, err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, ErrLocked) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("lock %s: %w", dir, err)
	}
	return func() { _ = f.Close() }, nil // closing releases the lock
}
