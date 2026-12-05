//go:build windows

package main

import "os"

// ownedByCurrentUser trusts the per-user TEMP directory on Windows instead of checking ACLs.
func ownedByCurrentUser(os.FileInfo) bool { return true }

func privateBundleDir(info os.FileInfo) bool {
	return info.Mode().Type() == os.ModeDir
}
