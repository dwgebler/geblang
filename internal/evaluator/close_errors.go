package evaluator

import (
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
)

// closeResource closes c, treating an already-closed handle or a peer that already reset the connection as a clean close.
func closeResource(c io.Closer) error {
	if err := c.Close(); err != nil && !alreadyClosedError(err) {
		return err
	}
	return nil
}

// alreadyClosedError reports a close error that leaves nothing to release; a TLS closeNotify write to a reset peer wraps ECONNRESET or EPIPE.
func alreadyClosedError(err error) bool {
	return errors.Is(err, os.ErrClosed) ||
		errors.Is(err, net.ErrClosed) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) ||
		strings.Contains(err.Error(), "use of closed network connection")
}
