package evaluator

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"testing"
)

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

func TestCloseResourceTreatsOnlyAlreadyClosedAsClean(t *testing.T) {
	notify := func(cause error) error {
		return fmt.Errorf("tls: failed to send closeNotify alert (but connection was closed anyway): %w", &net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", cause)})
	}
	clean := []error{nil, os.ErrClosed, net.ErrClosed, notify(syscall.ECONNRESET), notify(syscall.EPIPE)}
	for _, err := range clean {
		if got := closeResource(closerFunc(func() error { return err })); got != nil {
			t.Errorf("close error %v: got %v, want clean", err, got)
		}
	}
	raised := []error{errors.New("flush failed"), notify(syscall.ETIMEDOUT), os.ErrPermission}
	for _, err := range raised {
		if got := closeResource(closerFunc(func() error { return err })); got != err {
			t.Errorf("close error %v: got %v, want it raised", err, got)
		}
	}
}
