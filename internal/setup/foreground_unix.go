//go:build !windows

package setup

import "golang.org/x/sys/unix"

// inForeground reports whether the process may read the terminal fd. A job in the background is stopped when
// it tries. A terminal that is not the controlling one has no such rule.
func inForeground(fd int) bool {
	group, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	return err != nil || group == unix.Getpgrp()
}
