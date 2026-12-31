package native

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// DiskSpace reports on the volume that holds path.
func DiskSpace(path string) (DiskUsage, error) {
	fail := func(err error) (DiskUsage, error) {
		return DiskUsage{}, &os.PathError{Op: "diskSpace", Path: path, Err: err}
	}
	// The system call takes only a directory, and a file may be a link to another volume.
	dir, err := RealPath(path)
	if err != nil {
		return fail(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fail(err)
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	// A network share needs the trailing separator.
	if !strings.HasSuffix(dir, `\`) {
		dir += `\`
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return fail(err)
	}
	var available, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(name, &available, &total, &free); err != nil {
		return fail(err)
	}
	// A disk quota limits total but not free.
	return DiskUsage{Total: total, Used: total - min(free, total), Available: available}, nil
}
