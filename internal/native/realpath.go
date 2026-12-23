//go:build !windows

package native

import "path/filepath"

// RealPath resolves every link in p to the path of the file it names.
func RealPath(p string) (string, error) {
	return filepath.EvalSymlinks(p)
}
