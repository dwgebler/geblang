//go:build !unix

package sigexit

import "os"

// raise exits with STATUS_CONTROL_C_EXIT, the status of a Windows program that Ctrl+C or closing the console ends.
func raise(os.Signal) {
	status := uint32(0xC000013A)
	os.Exit(int(status))
}
