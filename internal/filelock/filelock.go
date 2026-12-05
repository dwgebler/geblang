// Package filelock takes whole-file locks that the OS releases when the holder closes the file or exits.
package filelock

import "os"

// Lock locks f shared or exclusive; with block false it reports false instead of waiting for a conflicting holder.
func Lock(f *os.File, exclusive, block bool) (bool, error) {
	return lock(f, exclusive, block)
}
