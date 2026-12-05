//go:build !windows

package main

import (
	"os"
	"syscall"
)

func ownedByCurrentUser(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

// privateBundleDir reports whether info (from Lstat) is a real directory that only the current user can write.
func privateBundleDir(info os.FileInfo) bool {
	return info.Mode().Type() == os.ModeDir && ownedByCurrentUser(info) && info.Mode().Perm()&0o022 == 0
}
