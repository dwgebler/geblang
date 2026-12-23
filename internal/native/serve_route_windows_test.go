//go:build windows

package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}
}

func TestServeRoutes_Route_JunctionsCannotLeaveTheSite(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for _, dir := range []string{"assets", "_lib"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{
		filepath.Join(outside, "secret.txt"):   "x",
		filepath.Join(outside, "index.html"):   "x",
		filepath.Join(root, "assets", "a.css"): "css",
		filepath.Join(root, "_lib", "key.txt"): "k",
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	junction(t, filepath.Join(root, "leak"), outside)
	junction(t, filepath.Join(root, "lib"), filepath.Join(root, "_lib"))
	junction(t, filepath.Join(root, "static"), filepath.Join(root, "assets"))
	routes, err := NewServeRoutes(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path string
		want string
	}{
		{"/leak/secret.txt", "notFound"},
		{"/leak/", "notFound"},
		{"/lib/key.txt", "notFound"},
		{"/static/a.css", "file"},
	}

	for _, c := range cases {
		got := routes.Route(c.path, "")

		if got.Kind != c.want {
			t.Errorf("Route(%q) = %+v, want kind %q", c.path, got, c.want)
		}
	}
}

func TestNewServeRoutes_RootReachedThroughAJunction(t *testing.T) {
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, "a.css"), []byte("css"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(t.TempDir(), "site")
	junction(t, site, real)

	routes, err := NewServeRoutes(site, nil, nil)

	if err != nil {
		t.Fatal(err)
	}
	if got := routes.Route("/a.css", ""); got.Kind != "file" {
		t.Errorf("Route(/a.css) = %+v, want a file", got)
	}
}

func TestServeRoutes_Route_RefusesPathsThroughAJunctionCycle(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"assets", "a", "b"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{"assets/a.css": "css", "a/x.txt": "x", "b/y.txt": "y"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{`static`: "assets", `assets\again`: "assets", `a\tob`: "b", `b\toa`: "a", `self`: "."} {
		junction(t, filepath.Join(root, link), filepath.Join(root, target))
	}
	routes, err := NewServeRoutes(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"/static/a.css": "file", "/a/tob/toa/x.txt": "file",
		"/assets/again/a.css": "notFound", "/assets/again": "notFound", "/static/again/a.css": "notFound",
		"/a/tob/toa/tob/y.txt": "notFound", "/self/assets/a.css": "notFound",
	}

	for path, want := range cases {
		got := routes.Route(path, "")

		if got.Kind != want {
			t.Errorf("Route(%q) = %+v, want kind %q", path, got, want)
		}
	}
}
