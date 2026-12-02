// Package idehost validates and binds the TCP listeners of the IDE servers.
package idehost

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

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
