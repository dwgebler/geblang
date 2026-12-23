package evaluator

import (
	"context"
	"fmt"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

func isPublicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func refusePublicError(addr netip.Addr) error {
	return fmt.Errorf("blockPrivateNetworks: refused connection to non-public address %s", addr.Unmap())
}

// refusePrivateDial runs after DNS for every direct connection, so redirects and rebinding are covered.
func refusePrivateDial(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if !isPublicAddress(addr) {
		return refusePublicError(addr)
	}
	return nil
}

type proxiedRequestKey struct{}

type privateNetworkGuard struct {
	base *http.Transport
}

// guardPrivateNetworks checks direct connections at dial time and proxied requests by resolving their target first.
func guardPrivateNetworks(transport *http.Transport) http.RoundTripper {
	guarded := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: refusePrivateDial}
	plain := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if ctx.Value(proxiedRequestKey{}) != nil {
			return plain.DialContext(ctx, network, address)
		}
		return guarded.DialContext(ctx, network, address)
	}
	return privateNetworkGuard{base: transport}
}

func (g privateNetworkGuard) RoundTrip(req *http.Request) (*http.Response, error) {
	if g.base.Proxy != nil {
		proxyURL, err := g.base.Proxy(req)
		if err != nil {
			return nil, err
		}
		if proxyURL != nil {
			if err := checkPublicHost(req.Context(), req.URL.Hostname()); err != nil {
				return nil, err
			}
			req = req.WithContext(context.WithValue(req.Context(), proxiedRequestKey{}, true))
		}
	}
	return g.base.RoundTrip(req)
}

func (g privateNetworkGuard) CloseIdleConnections() {
	g.base.CloseIdleConnections()
}

func checkPublicHost(ctx context.Context, host string) error {
	if addr, err := netip.ParseAddr(host); err == nil {
		if !isPublicAddress(addr) {
			return refusePublicError(addr)
		}
		return nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return err
	}
	for _, addr := range addrs {
		if !isPublicAddress(addr) {
			return refusePublicError(addr)
		}
	}
	return nil
}

// withPrivateNetworkGuard returns a copy of client that refuses non-public addresses when opts.blockPrivateNetworks is true.
func withPrivateNetworkGuard(client *http.Client, opts runtime.Dict, label string) (*http.Client, error) {
	value, ok := dictField(opts, "blockPrivateNetworks")
	if !ok {
		return client, nil
	}
	flag, isBool := value.(runtime.Bool)
	if !isBool {
		return nil, native.OptionValueError("%s blockPrivateNetworks must be a bool", label)
	}
	if !flag.Value {
		return client, nil
	}
	base := http.DefaultTransport.(*http.Transport)
	if own, ok := client.Transport.(*http.Transport); ok {
		base = own
	}
	transport := base.Clone()
	// Serves one call, so a kept-alive connection could never be reused.
	transport.DisableKeepAlives = true
	guarded := *client
	guarded.Transport = guardPrivateNetworks(transport)
	return &guarded, nil
}
