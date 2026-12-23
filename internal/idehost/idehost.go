// Package idehost validates and binds the TCP listeners of the IDE servers.
package idehost

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
)

// ClientGone reports a read error that means the client ended the session.
func ClientGone(err error) bool {
	// A client that hangs up with unread replies resets the connection; that is a disconnect, not a bad frame.
	return err == io.EOF || errors.Is(err, syscall.ECONNRESET)
}

// Check rejects empty and unspecified (wildcard) bind hosts.
func Check(host string) error {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return fmt.Errorf("--host requires a concrete interface address such as 127.0.0.1")
	}
	bare := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
	if addr, err := netip.ParseAddr(bare); err == nil && addr.Unmap().WithZone("").IsUnspecified() {
		return wildcard(host)
	}
	return nil
}

// Listen binds host:port after Check, refusing a host that resolves to a wildcard.
func Listen(host string, port int) (net.Listener, error) {
	if err := Check(host); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && tcp.IP.IsUnspecified() {
		_ = ln.Close()
		return nil, wildcard(host)
	}
	return ln, nil
}

func wildcard(host string) error {
	return fmt.Errorf("--host %q is a wildcard address that listens on every interface; pass a concrete interface address such as 127.0.0.1", host)
}

// MaxFrameBytes bounds one DAP or LSP message body.
const MaxFrameBytes = 64 << 20

const maxHeaderLine = 4096

// ReadFrameLength returns a header block's Content-Length, refusing other headers so an HTTP request is never read as a message.
func ReadFrameLength(r *bufio.Reader) (int, error) {
	length := -1
	for {
		line, err := readHeaderLine(r)
		if err != nil {
			return 0, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		switch {
		case ok && strings.EqualFold(name, "Content-Length"):
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 0 {
				return 0, fmt.Errorf("invalid Content-Length %q", strings.TrimSpace(value))
			}
			if n > MaxFrameBytes {
				return 0, fmt.Errorf("message of %d bytes exceeds the %d byte limit", n, MaxFrameBytes)
			}
			length = n
		case ok && strings.EqualFold(name, "Content-Type"):
		default:
			return 0, fmt.Errorf("unexpected header line %q", line)
		}
	}
	if length < 0 {
		return 0, fmt.Errorf("missing Content-Length header")
	}
	return length, nil
}

func readHeaderLine(r *bufio.Reader) (string, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxHeaderLine {
			return "", fmt.Errorf("header line longer than %d bytes", maxHeaderLine)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return "", err
		}
		return string(line), nil
	}
}
