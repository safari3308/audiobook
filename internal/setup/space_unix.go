//go:build !windows

package setup

import "golang.org/x/sys/unix"

// freeSpace is how many bytes can still be written on the volume of dir.
func freeSpace(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:unconvert // the types differ between systems
}

// flush asks the system to write what it still holds in memory to disk.
func flush() { unix.Sync() }
