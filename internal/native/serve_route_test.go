package native

import (
	"os"
	"path/filepath"
	"testing"
)

func serveRouteSite(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	files := map[string]string{
		"style.css": "css", "about.gb": "", "docs/index.html": "docs", "blog/index.gb": "",
		"_lib/x.txt": "", ".env": "", "plain/a.txt": "a", "home/index.html": "home",
	}
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "out.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "style.css"), filepath.Join(root, "link.css")); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestServeRoutes_Route_FollowsTheDocumentRootOrder(t *testing.T) {
	root := serveRouteSite(t)
	routes, err := NewServeRoutes(root, []string{"/about", "/home", "/", "/blog/"}, []bool{true, false, false, true})
	if err != nil {
		t.Fatal(err)
	}
	real := routes.root
	cases := []struct {
		path, query string
		want        ServeRoute
	}{
		{"/style.css", "", ServeRoute{Kind: "file", File: filepath.Join(real, "style.css")}},
		{"/link.css", "", ServeRoute{Kind: "file", File: filepath.Join(real, "style.css")}},
		{"/out.txt", "", ServeRoute{Kind: "notFound"}},
		{"/about.gb", "", ServeRoute{Kind: "notFound"}},
		{"/_lib/x.txt", "", ServeRoute{Kind: "notFound"}},
		{"/.env", "", ServeRoute{Kind: "notFound"}},
		{"/style.css/", "", ServeRoute{Kind: "notFound"}},
		{"/", "", ServeRoute{Kind: "index", Route: "/", Page: 2}},
		{"/blog", "q=1", ServeRoute{Kind: "redirect", Location: "/blog/?q=1"}},
		{"/blog", "", ServeRoute{Kind: "redirect", Location: "/blog/"}},
		{"/blog/", "", ServeRoute{Kind: "index", Route: "/blog/", Page: 3, Request: true}},
		{"/docs/", "", ServeRoute{Kind: "file", File: filepath.Join(real, "docs", "index.html")}},
		{"/plain/", "", ServeRoute{Kind: "notFound"}},
		{"/home", "", ServeRoute{Kind: "redirect", Location: "/home/"}},
		{"/about", "", ServeRoute{Kind: "page", Route: "/about", Request: true}},
		{"/about/", "", ServeRoute{Kind: "page", Route: "/about", Request: true, PathInfo: "/"}},
		{"/about/x/y", "", ServeRoute{Kind: "page", Route: "/about", Request: true, PathInfo: "/x/y"}},
		{"//about//x/", "", ServeRoute{Kind: "page", Route: "/about", Request: true, PathInfo: "/x/"}},
		{"/blog/post", "", ServeRoute{Kind: "notFound"}},
		{"/nope", "", ServeRoute{Kind: "notFound"}},
	}

	for _, c := range cases {
		got := routes.Route(c.path, c.query)

		if got != c.want {
			t.Errorf("Route(%q, %q) = %+v, want %+v", c.path, c.query, got, c.want)
		}
	}
}

func TestServeRoutes_Route_RootWithoutIndexPageSendsIndexHTML(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	routes, err := NewServeRoutes(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	got := routes.Route("/", "")

	if got.Kind != "file" || filepath.Base(got.File) != "index.html" {
		t.Fatalf("got %+v", got)
	}
}

func TestServeRoutes_Route_NeverLeavesTheSiteOrServesPrivateFiles(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"about.gb": "src", "_lib/db.gb": "src", "_lib/key.txt": "k", ".env": "DB=x",
		"blog/index.gb": "", "a b/index.html": "space",
	}
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"env.txt": ".env", "key.txt": "_lib/key.txt", "page.txt": "about.gb", "lib": "_lib", "hidden": ".",
	}
	for name, target := range links {
		if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := NewServeRoutes(root, []string{"/about", "/blog/"}, []bool{false, false})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path string
		want ServeRoute
	}{
		{"/env.txt", ServeRoute{Kind: "notFound"}},
		{"/key.txt", ServeRoute{Kind: "notFound"}},
		{"/page.txt", ServeRoute{Kind: "notFound"}},
		{"/lib/key.txt", ServeRoute{Kind: "notFound"}},
		{"/lib/", ServeRoute{Kind: "notFound"}},
		{"/lib", ServeRoute{Kind: "notFound"}},
		{"/about.GB", ServeRoute{Kind: "notFound"}},
		{"/a b", ServeRoute{Kind: "redirect", Location: "/a%20b/"}},
		{"//evil.example/../blog", ServeRoute{Kind: "redirect", Location: "/blog/"}},
		{"//evil.example/blog/../../blog", ServeRoute{Kind: "redirect", Location: "/blog/"}},
	}

	for _, c := range cases {
		got := routes.Route(c.path, "")

		if got != c.want {
			t.Errorf("Route(%q) = %+v, want %+v", c.path, got, c.want)
		}
	}
}

func TestServeRoutes_Route_RefusesPathsThroughALinkCycle(t *testing.T) {
	root := t.TempDir()
	for path, body := range map[string]string{"plain/a.txt": "a", "a/x.txt": "x", "b/y.txt": "y"} {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{"linked": "plain", "plain/again": "plain", "a/tob": "b", "b/toa": "a", "self": "."}
	for name, target := range links {
		if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := NewServeRoutes(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"/linked/a.txt": "file", "/linked": "redirect", "/a/tob/y.txt": "file", "/a/tob/toa/x.txt": "file",
		"/plain/again/a.txt": "notFound", "/plain/again": "notFound", "/linked/again/a.txt": "notFound",
		"/a/tob/toa/tob/y.txt": "notFound", "/self/plain/a.txt": "notFound",
	}

	for path, want := range cases {
		got := routes.Route(path, "")

		if got.Kind != want {
			t.Errorf("Route(%q) = %+v, want kind %q", path, got, want)
		}
	}
}
