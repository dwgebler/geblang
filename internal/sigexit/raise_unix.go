//go:build unix

package sigexit

import (
	"os"
	"syscall"
)

func raise(sig os.Signal) {
	_ = syscall.Kill(syscall.Getpid(), sig.(syscall.Signal))
}
