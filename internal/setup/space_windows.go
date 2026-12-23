package setup

import "golang.org/x/sys/windows"

// freeSpace is how many bytes can still be written on the volume of dir.
func freeSpace(dir string) (uint64, error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(path, &free, nil, nil)
	return free, err
}

// flush does nothing: Windows has no call that writes everything to disk without rights of an administrator.
func flush() {}
