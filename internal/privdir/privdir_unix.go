//go:build !windows

package privdir

import (
	"os"
	"syscall"
)

func Owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

// Private reports whether info (from Lstat) is a real directory that only the current user can write.
func Private(info os.FileInfo) bool {
	return info.Mode().Type() == os.ModeDir && Owned(info) && info.Mode().Perm()&0o022 == 0
}

// PrivateFile reports whether info (from Lstat) is a regular file only the current user can read or write.
func PrivateFile(info os.FileInfo) bool {
	return info.Mode().IsRegular() && Owned(info) && info.Mode().Perm()&0o077 == 0
}
