//go:build !linux && !darwin && !windows

package native

import "errors"

func DiskSpace(path string) (DiskUsage, error) {
	return DiskUsage{}, errors.New("io.diskSpace is not supported on this platform")
}
