//go:build linux || darwin

package native

import (
	"os"
	"syscall"
)

// DiskSpace reports on the filesystem that holds path.
func DiskSpace(path string) (DiskUsage, error) {
	var fs syscall.Statfs_t
	for {
		err := syscall.Statfs(path, &fs)
		if err == nil {
			break
		}
		if err != syscall.EINTR {
			return DiskUsage{}, &os.PathError{Op: "diskSpace", Path: path, Err: err}
		}
	}
	unit := statfsBlockSize(&fs)
	return DiskUsage{Total: fs.Blocks * unit, Used: (fs.Blocks - fs.Bfree) * unit, Available: fs.Bavail * unit}, nil
}
