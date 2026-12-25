//go:build !windows

package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type docRootCase struct {
	path     string
	status   int
	body     string
	location string
}

var docRootRoutes = []docRootCase{
	{path: "/", status: 200, body: "home route=/ info=[]"},
	{path: "/about", status: 200, body: "about route=/about info=[] hits=1"},
	{path: "/about/x/y", status: 200, body: "about route=/about info=[/x/y] hits=1"},
	{path: "//about//x/", status: 200, body: "about route=/about info=[/x/] hits=1"},
	{path: "/blog", status: 308, location: "/blog/"},
	{path: "/blog?a=1", status: 308, location: "/blog/?a=1"},
	{path: "/blog/", status: 200, body: "blog index route=/blog/ info=[]"},
	{path: "/blog/post/7", status: 200, body: "post route=/blog/post info=[/7]"},
	{path: "/blog/index", status: 404, body: "missing /blog/index"},
	{path: "/style.css", status: 200, body: "body { color: red; }\n"},
	{path: "/notes", status: 200, body: "static notes\n"},
	{path: "/notes/x", status: 200, body: "notes page info=[/x]"},
	{path: "/docs", status: 308, location: "/docs/"},
	{path: "/docs/", status: 200, body: "<p>docs index</p>\n"},
	{path: "/boom", status: 500, body: "failed /boom: boom"},
	{path: "/nope", status: 404, body: "missing /nope"},
	{path: "/about.gb", status: 404, body: "missing /about.gb"},
	{path: "/_lib/greet", status: 404, body: "missing /_lib/greet"},
	{path: "/_lib/readme.txt", status: 404, body: "missing /_lib/readme.txt"},
	{path: "/_404", status: 404, body: "missing /_404"},
	{path: "/.env", status: 404, body: "missing /.env"},
	{path: "/.hidden/secret.txt", status: 404, body: "missing /.hidden/secret.txt"},
	{path: "/.hidden/", status: 404, body: "missing /.hidden/"},
	{path: "/a/%2e%2e/.env", status: 400, body: "invalid request path\n"},
	{path: "/outside.txt", status: 404, body: "missing /outside.txt"},
	{path: "/plain/", status: 404, body: "missing /plain/"},
	{path: "/linked/a.txt", status: 200, body: "a\n"},
	{path: "/linked", status: 308, location: "/linked/"},
	{path: "/shelf/outside.txt", status: 404, body: "missing /shelf/outside.txt"},
	{path: "/private/readme.txt", status: 404, body: "missing /private/readme.txt"},
	{path: "/plain/again/a.txt", status: 404, body: "missing /plain/again/a.txt"},
	{path: "/plain/again", status: 404, body: "missing /plain/again"},
	{path: "/linked/again/a.txt", status: 404, body: "missing /linked/again/a.txt"},
	{path: "/catalog", status: 308, location: "/catalog/"},
	{path: "/catalog/", status: 404, body: "missing /catalog/"},
	{path: "/catalog/item", status: 200, body: "item route=/catalog/item"},
	{path: "/empty", status: 308, location: "/empty/"},
	{path: "/geblang.yaml", status: 404, body: "missing /geblang.yaml"},
	{path: "/geblang.lock", status: 404, body: "missing /geblang.lock"},
	{path: "/geblang.yml", status: 404, body: "missing /geblang.yml"},
	{path: "/plain/geblang.json", status: 404, body: "missing /plain/geblang.json"},
	{path: "/plain/Geblang.JSON", status: 404, body: "missing /plain/Geblang.JSON"},
	{path: "/linked/geblang.yaml", status: 404, body: "missing /linked/geblang.yaml"},
	{path: "/plain/geblang.lock", status: 404, body: "missing /plain/geblang.lock"},
	{path: "/plain/Geblang.YAML", status: 404, body: "missing /plain/Geblang.YAML"},
	{path: "/plain/manifest.txt", status: 404, body: "missing /plain/manifest.txt"},
}

// docRootSite copies the docroot fixture and adds folders without an index or any file to bundle, project manifests, links leaving the root or into it, and a link cycle.
func docRootSite(t *testing.T, fixture string) string {
	t.Helper()
	dst := t.TempDir()
	src := serveFixture(t, fixture)
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	if fixture == "docroot" {
		if err := os.MkdirAll(filepath.Join(dst, "plain"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dst, "plain", "a.txt"), "a\n")
		for _, manifest := range []string{"geblang.yaml", "geblang.lock", filepath.Join("plain", "geblang.yaml"), filepath.Join("plain", "geblang.lock"), filepath.Join("plain", "Geblang.YAML"), "geblang.yml", filepath.Join("plain", "geblang.json"), filepath.Join("plain", "Geblang.JSON")} {
			writeFile(t, filepath.Join(dst, manifest), "name: site\n")
		}
		if err := os.MkdirAll(filepath.Join(dst, "catalog"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dst, "catalog", "item.gb"), "import http;\n\nexport func handle(Request req): Response {\n    return http.response(\"item route=\" + req.routePath);\n}\n")
		if err := os.MkdirAll(filepath.Join(dst, "empty"), 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside.txt")
		writeFile(t, outside, "outside\n")
		links := map[string]string{
			"outside.txt": outside, "shelf": filepath.Dir(outside), "linked": filepath.Join(dst, "plain"),
			"private": filepath.Join(dst, "_lib"), filepath.Join("plain", "again"): filepath.Join(dst, "plain"),
			filepath.Join("plain", "manifest.txt"): filepath.Join(dst, "geblang.yaml"),
		}
		for name, target := range links {
			if err := os.Symlink(target, filepath.Join(dst, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dst
}

func docRootMismatches(t *testing.T, base string) []string {
	t.Helper()
	var bad []string
	for _, c := range docRootRoutes {
		status, body, headers := fetch(t, "GET", base+c.path, "")
		if status != c.status || (c.location == "" && body != c.body) || headers.Get("Location") != c.location {
			bad = append(bad, c.path+": "+headers.Get("Location")+" "+strings.TrimSpace(body)+" status "+strconv.Itoa(status))
		}
	}
	return bad
}

func TestServeDocRoot_RoutesStaticFoldersAndPages_OnBothRuntimes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := docRootSite(t, "docroot")
	for name, flags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, bin, append(append([]string{"serve"}, flags...), site, "--port", "0")...)
			base := "http://" + p.awaitListeners(1, 1)["http"]

			bad := docRootMismatches(t, base)
			headStatus, headBody, headHeaders := fetch(t, "HEAD", base+"/style.css", "")
			code := p.terminate()

			if len(bad) > 0 {
				t.Fatalf("routes differ:\n%s", strings.Join(bad, "\n"))
			}
			if headStatus != 200 || headBody != "" || !strings.HasPrefix(headHeaders.Get("Content-Type"), "text/css") || headHeaders.Get("ETag") == "" {
				t.Fatalf("HEAD /style.css: %d %q %v", headStatus, headBody, headHeaders)
			}
			if code != 0 {
				t.Fatalf("exit %d: %s", code, p.stderrText())
			}
		})
	}
}

func TestServeDocRoot_SharedOptInKeepsStateAndRunsShutdown(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := docRootSite(t, "docroot_shared")
	p := startServe(t, bin, "serve", site, "--port", "0")
	base := "http://" + p.awaitListeners(1, 1)["http"]

	_, first, _ := fetch(t, "GET", base+"/count", "")
	_, second, _ := fetch(t, "GET", base+"/count", "")
	code := p.terminate()

	if first != "hits=1" || second != "hits=2" {
		t.Fatalf("shared state: %q %q", first, second)
	}
	if code != 0 || !strings.Contains(p.stdout.String(), "docroot shutdown") {
		t.Fatalf("shutdown: exit %d stdout %q", code, p.stdout.String())
	}
}

func TestServeDocRoot_DefaultsWithoutSpecialPages(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := t.TempDir()
	writeFile(t, filepath.Join(site, "boom.gb"), "import http;\nexport func handle(Request r): Response {\n    throw ValueError(\"boom\");\n}\n")
	p := startServe(t, bin, "serve", site, "--port", "0")
	base := "http://" + p.awaitListeners(1, 1)["http"]

	missingStatus, missingBody, _ := fetch(t, "GET", base+"/nope", "")
	rootStatus, _, _ := fetch(t, "GET", base+"/", "")
	boomStatus, _, _ := fetch(t, "GET", base+"/boom", "")
	p.terminate()

	if missingStatus != 404 || missingBody != "not found\n" || rootStatus != 404 {
		t.Fatalf("defaults: %d %q, root %d", missingStatus, missingBody, rootStatus)
	}
	if boomStatus != 500 {
		t.Fatalf("throwing page: %d", boomStatus)
	}
}

func TestServeDocRoot_InvalidPages_ExitWithUsageErrorListingEach(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := t.TempDir()
	page := "import http;\nexport func handle(Request r): Response {\n    return http.response(\"x\");\n}\n"
	writeFile(t, filepath.Join(site, "nohandle.gb"), "export func other(): void {}\n")
	writeFile(t, filepath.Join(site, "both.gb"), page+"export func main(): void {}\n")
	writeFile(t, filepath.Join(site, "bad-name.gb"), page)
	writeFile(t, filepath.Join(site, "broken.gb"), "export func handle(\n")
	writeFile(t, filepath.Join(site, "json.gb"), page)
	writeFile(t, filepath.Join(site, "_serve.gb"), page)
	writeFile(t, filepath.Join(site, "ok.gb"), page)
	writeFile(t, filepath.Join(site, "letmain.gb"), page+"export let main = 1;\n")

	out, err := exec.Command(bin, "serve", site, "--port", "0").CombinedOutput()

	exit, _ := err.(*exec.ExitError)
	if exit == nil || exit.ExitCode() != 2 {
		t.Fatalf("exit: %v\n%s", err, out)
	}
	for _, want := range []string{
		"nohandle.gb does not export handle",
		"both.gb exports main",
		"bad-name.gb cannot form a module name",
		"broken.gb:",
		"json.gb shares its name with the json module",
		"_serve.gb exports handle",
		"letmain.gb exports main",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestServeDocRoot_Dev_PicksUpAddedEditedAndRemovedPages(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := t.TempDir()
	page := func(word string) string {
		return "import http;\nexport func handle(Request r): Response {\n    return http.response(\"" + word + "\");\n}\n"
	}
	writeFile(t, filepath.Join(site, "index.gb"), page("v1"))
	p := startServe(t, bin, "serve", "--dev", site, "--port", "0")
	base := "http://" + p.awaitListeners(1, 1)["http"]
	_, before, _ := fetch(t, "GET", base+"/", "")

	writeFile(t, filepath.Join(site, "added.gb"), page("added"))
	base = "http://" + p.awaitListeners(1, 2)["http"]
	_, added, _ := fetch(t, "GET", base+"/added", "")
	rewrite(t, filepath.Join(site, "index.gb"), "v1", "v2")
	base = "http://" + p.awaitListeners(1, 3)["http"]
	_, edited, _ := fetch(t, "GET", base+"/", "")
	if err := os.Remove(filepath.Join(site, "added.gb")); err != nil {
		t.Fatal(err)
	}
	base = "http://" + p.awaitListeners(1, 4)["http"]
	removedStatus, _, _ := fetch(t, "GET", base+"/added", "")
	rewrite(t, filepath.Join(site, "index.gb"), "return", "return return")
	awaitStderr(t, p, "not reloading")
	_, kept, _ := fetch(t, "GET", base+"/", "")
	writeFile(t, filepath.Join(site, "late.txt"), "late\n")
	_, static, _ := fetch(t, "GET", base+"/late.txt", "")
	p.terminate()

	if before != "v1" || added != "added" || edited != "v2" || removedStatus != 404 || kept != "v2" || static != "late\n" {
		t.Fatalf("dev reloads: %q %q %q %d %q %q", before, added, edited, removedStatus, kept, static)
	}
}

func TestServeDocRoot_CachedRunAndBuiltBinaryRouteIdentically(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	cacheRoot := isolatedBytecodeCache(t)
	site := docRootSite(t, "docroot")
	var cached []int
	var bad [][]string
	for run := 0; run < 2; run++ {
		p := startServe(t, bin, "serve", site, "--port", "0")
		bad = append(bad, docRootMismatches(t, "http://"+p.awaitListeners(1, 1)["http"]))
		p.terminate()
		cached = append(cached, countFiles(t, cacheRoot, ".gbc"))
	}
	out := filepath.Join(t.TempDir(), "site")
	if data, err := exec.Command(bin, "build", "--serve", "--out", out, site).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	if err := os.RemoveAll(site); err != nil {
		t.Fatal(err)
	}

	p := startServe(t, out, "--port", "0")
	built := docRootMismatches(t, "http://"+p.awaitListeners(1, 1)["http"])
	code := p.terminate()

	if cached[0] == 0 || cached[1] != cached[0] {
		t.Fatalf("bytecode cache entries after each run: %v", cached)
	}
	if len(bad[0])+len(bad[1]) > 0 {
		t.Fatalf("serve runs differ:\n%v", bad)
	}
	if len(built) > 0 || code != 0 {
		t.Fatalf("built binary (exit %d) differs:\n%s", code, strings.Join(built, "\n"))
	}
}

func TestServeDocRoot_DictTypedSpecialPagesGetTheRequestDict(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := t.TempDir()
	writeFile(t, filepath.Join(site, "_404.gb"), "export func handle(dict<string, any> req): dict<string, any> {\n    return {\"status\": 404, \"headers\": {}, \"body\": \"gone ${req[\"path\"]}\"};\n}\n")
	writeFile(t, filepath.Join(site, "_error.gb"), "export func handle(dict<string, any> req, Error err): dict<string, any> {\n    return {\"status\": 500, \"headers\": {}, \"body\": \"err ${req[\"pathInfo\"]} ${err.message}\"};\n}\n")
	writeFile(t, filepath.Join(site, "boom.gb"), "import http;\nexport func handle(Request r): Response {\n    throw ValueError(\"bad\");\n}\n")
	p := startServe(t, bin, "serve", site, "--port", "0")
	base := "http://" + p.awaitListeners(1, 1)["http"]

	missingStatus, missing, _ := fetch(t, "GET", base+"/nope", "")
	boomStatus, boom, _ := fetch(t, "GET", base+"/boom/x", "")
	p.terminate()

	if missingStatus != 404 || missing != "gone /nope" {
		t.Fatalf("_404: %d %q", missingStatus, missing)
	}
	if boomStatus != 500 || boom != "err /x bad" {
		t.Fatalf("_error: %d %q", boomStatus, boom)
	}
}

func TestServeDocRoot_HandlerShapesFollowTheListenRule_OnBothRuntimesAndBuilt(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := t.TempDir()
	writeFile(t, filepath.Join(site, "anyarg.gb"), "export func handle(any req): dict<string, any> {\n    return {\"status\": 200, \"headers\": {}, \"body\": typeof(req)};\n}\n")
	writeFile(t, filepath.Join(site, "letdict.gb"), "func page(dict<string, any> req): dict<string, any> {\n    return {\"status\": 200, \"headers\": {}, \"body\": \"dict ${req[\"path\"]}\"};\n}\nexport let handle = page;\n")
	writeFile(t, filepath.Join(site, "letreq.gb"), "import http;\nfunc page(Request req): Response {\n    return http.response(\"Request ${req.pathInfo}\");\n}\nexport let handle = page;\n")
	writeFile(t, filepath.Join(site, "_404.gb"), "func missing(dict<string, any> req): dict<string, any> {\n    return {\"status\": 404, \"headers\": {}, \"body\": \"gone ${req[\"path\"]}\"};\n}\nexport let handle = missing;\n")
	writeFile(t, filepath.Join(site, "later.gb"), "import http;\nexport async func handle(http.Request req): any {\n    return http.response(\"later ${req.pathInfo}\");\n}\n")
	writeFile(t, filepath.Join(site, "forms.gb"), "import http;\nexport func handle(http.Request req): any {\n    return http.response(\"object\");\n}\nexport func handle(dict<string, any> req, int n): any {\n    return n;\n}\nexport func handle(): any {\n    return 0;\n}\n")
	writeFile(t, filepath.Join(site, "fails.gb"), "import http;\nexport async func handle(http.Request req): any {\n    throw ValueError(\"late\");\n}\n")
	writeFile(t, filepath.Join(site, "nested.gb"), "import async;\nimport http;\nasync func load(): any {\n    await async.sleep(1);\n    throw ValueError(\"inner\");\n}\nexport async func handle(http.Request req): any {\n    return load();\n}\n")
	writeFile(t, filepath.Join(site, "task.gb"), "import async;\nimport http;\nexport func handle(http.Request req): any {\n    return async.run(func(): any {\n        throw ValueError(\"task\");\n    });\n}\n")
	writeFile(t, filepath.Join(site, "_error.gb"), "import http;\nexport async func handle(http.Request req, Error err): any {\n    return http.response(\"caught ${err.message}\", 500);\n}\nexport func handle(dict<string, any> req): any {\n    return req;\n}\nexport func handle(dict<string, any> req, int code): any {\n    return code;\n}\n")
	want := map[string]string{"/anyarg": "dict", "/letdict": "dict /letdict", "/letreq/x": "Request /x", "/nope": "gone /nope", "/later/y": "later /y", "/forms": "object", "/fails": "caught late", "/nested": "caught inner", "/task": "caught task"}
	shapes := func(base string) []string {
		var bad []string
		for path, body := range want {
			if _, got, _ := fetch(t, "GET", base+path, ""); got != body {
				bad = append(bad, path+": "+got)
			}
		}
		return bad
	}
	out := filepath.Join(t.TempDir(), "site")
	if data, err := exec.Command(bin, "build", "--serve", "--out", out, site).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}

	results := map[string][]string{}
	for name, args := range map[string][]string{
		"vm":        {"serve", site, "--port", "0"},
		"evaluator": {"serve", "--disable-vm", site, "--port", "0"},
	} {
		p := startServe(t, bin, args...)
		results[name] = shapes("http://" + p.awaitListeners(1, 1)["http"])
		p.terminate()
	}
	p := startServe(t, out, "--port", "0")
	results["built"] = shapes("http://" + p.awaitListeners(1, 1)["http"])
	p.terminate()

	for name, bad := range results {
		if len(bad) > 0 {
			t.Errorf("%s: %v", name, bad)
		}
	}
}
