//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"testing"
)

func getWithHost(t *testing.T, addr, host string) *http.Response {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /p?q=1 HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", host)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestServe_RedirectHTTPS_RefusesHostsThatAreNotPlainNamesAndIsNeverCached(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	app := serveFixture(t, "basic", "app.gb")
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, bin, append(append([]string{"serve"}, runtimeFlags...), app, "--port", "0", "--https-port", "0", "--self-signed", "--redirect-https")...)
			addrs := p.awaitListeners(2, 1)
			_, httpsPort, _ := net.SplitHostPort(addrs["https"])

			named := getWithHost(t, addrs["http"], "Example.test:80")
			ipv6 := getWithHost(t, addrs["http"], "[::1]:80")
			hostile := map[string]int{}
			for _, host := range []string{"evil.test%2F", "a;b.test", "x'y.test", "evil.test*"} {
				hostile[host] = getWithHost(t, addrs["http"], host).StatusCode
			}

			if named.StatusCode != http.StatusPermanentRedirect || named.Header.Get("Location") != "https://Example.test:"+httpsPort+"/p?q=1" {
				t.Errorf("named host: %d %q", named.StatusCode, named.Header.Get("Location"))
			}
			if named.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("redirect Cache-Control %q, want no-store", named.Header.Get("Cache-Control"))
			}
			if ipv6.Header.Get("Location") != "https://[::1]:"+httpsPort+"/p?q=1" {
				t.Errorf("ipv6 host: %d %q", ipv6.StatusCode, ipv6.Header.Get("Location"))
			}
			for host, status := range hostile {
				if status != http.StatusBadRequest {
					t.Errorf("Host %q: status %d, want 400", host, status)
				}
			}
		})
	}
}
