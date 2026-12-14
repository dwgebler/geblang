//go:build windows

package privdir

import "os"

// Owned trusts per-user directories on Windows instead of checking ACLs.
func Owned(os.FileInfo) bool { return true }

func Private(info os.FileInfo) bool {
	return info.Mode().Type() == os.ModeDir
}

func PrivateFile(info os.FileInfo) bool {
	return info.Mode().IsRegular()
}
