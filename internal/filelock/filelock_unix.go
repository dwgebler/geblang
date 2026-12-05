//go:build !windows

package filelock

import (
	"os"
	"syscall"
)

// OpenBlocksRename reports whether an open file handle stops its directory being renamed.
const OpenBlocksRename = false

func lock(f *os.File, exclusive, block bool) (bool, error) {
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	if !block {
		mode |= syscall.LOCK_NB
	}
	for {
		err := syscall.Flock(int(f.Fd()), mode)
		switch {
		case err == nil:
			return true, nil
		case err == syscall.EINTR:
			continue
		case !block && (err == syscall.EWOULDBLOCK || err == syscall.EAGAIN):
			return false, nil
		default:
			return false, err
		}
	}
}
