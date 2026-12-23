//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func hostileSite(t *testing.T) string {
	t.Helper()
	site := filepath.Join(t.TempDir(), "site")
	for _, dir := range []string{"blog", "_lib"} {
		if err := os.MkdirAll(filepath.Join(site, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(site, "index.gb"), "import http;\n\nexport func handle(): Response {\n    return http.response(\"home\");\n}\n")
	writeFile(t, filepath.Join(site, "about.gb"), "import http;\n\nexport func handle(): Response {\n    return http.response(\"about\");\n}\n")
	writeFile(t, filepath.Join(site, "blog", "post.html"), "post")
	writeFile(t, filepath.Join(site, ".env"), "DB_PASSWORD=secret")
	writeFile(t, filepath.Join(site, "_lib", "key.txt"), "secret")
	for name, target := range map[string]string{"env.txt": ".env", "key.txt": "_lib/key.txt", "page.txt": "about.gb", "lib": "_lib"} {
		if err := os.Symlink(filepath.Join(site, target), filepath.Join(site, name)); err != nil {
			t.Fatal(err)
		}
	}
	return site
}

// rawGet sends target unchanged, as a hostile client can.
func rawGet(t *testing.T, addr, target string) (int, string) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target, addr)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode, resp.Header.Get("Location")
}

func hostileMismatches(t *testing.T, addr string) []string {
	t.Helper()
	cases := []struct {
		target, location string
		status           int
	}{
		{"//evil.example/..%2Fblog", "", 400},
		{"//evil.example/%2E%2E/blog", "", 400},
		{"/blog", "/blog/", 308},
		{"/env.txt", "", 404},
		{"/key.txt", "", 404},
		{"/page.txt", "", 404},
		{"/lib/key.txt", "", 404},
		{"/about.GB", "", 404},
		{"/blog/post.html", "", 200},
	}
	var bad []string
	for _, c := range cases {
		status, location := rawGet(t, addr, c.target)
		if status != c.status || location != c.location {
			bad = append(bad, fmt.Sprintf("%s: %d %q, want %d %q", c.target, status, location, c.status, c.location))
		}
	}
	return bad
}

func TestServeDocRoot_HostileRequests_StayOnSiteAndNeverReachPrivateFiles(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := hostileSite(t)
	out := filepath.Join(t.TempDir(), "site-bin")
	if data, err := exec.Command(bin, "build", "--serve", "--out", out, site).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	runs := map[string][]string{
		"vm":        {bin, "serve", site, "--port", "0"},
		"evaluator": {bin, "serve", "--disable-vm", site, "--port", "0"},
		"built":     {out, "--port", "0"},
	}

	for name, args := range runs {
		p := startServe(t, args[0], args[1:]...)
		bad := hostileMismatches(t, p.awaitListeners(1, 1)["http"])
		p.terminate()

		if len(bad) > 0 {
			t.Errorf("%s:\n%v", name, bad)
		}
	}
}
