package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const nestedImportsMain = `module main;
import io;
import errors;
import mboth;
from mdec import tag;

@tag
func decorated(): string { return "mdec"; }

func viaFunc(): string { import mfunc; return mfunc.v(); }

class Box {
    func get(): string { import mmethod; return mmethod.v(); }
    static func make(): string { import mstatic; return mstatic.v(); }
}

func gen(): generator<string> { import mgen; yield mgen.v(); }

async func later(): string { import masync; return masync.v(); }

func viaTry(): list<string> {
    list<string> out = [];
    try { import mtry; out.push(mtry.v()); throw ValueError("x"); }
    catch (ValueError e) { import mcatch; out.push(mcatch.v()); }
    finally { import mfinally; out.push(mfinally.v()); }
    return out;
}

init {
    import minit;
    io.println(minit.v());
}

export func main(list<string> args): int {
    list<string> out = [mboth.v(), decorated(), viaFunc(), Box().get(), Box.make()];
    let c = func(): void { import mclosure; out.push(mclosure.v()); };
    c();
    let f = () => { import marrow; return marrow.v(); };
    out.push(f());
    if (args.length() >= 0) { import mif; out.push(mif.v()); }
    for (i in [1]) { import mloop; out.push(mloop.v()); }
    int n = 0;
    while (n < 1) { import mwhile; out.push(mwhile.v()); n += 1; }
    for (x in viaTry()) { out.push(x); }
    string m = match (1) { case 1 => (func(): string { import mmatch; return mmatch.v(); })(); default => "none"; };
    out.push(m);
    for (g in gen()) { out.push(g); }
    out.push(await later());
    if (true) { from mfrom import v; out.push(v()); }
    if (true) { import mboth as again; out.push(again.v()); }
    if (true) { import mlazy; out.push(mlazy.v()); }
    if (true) { import pkgdep; out.push(pkgdep.v()); }
    if (true) { import strings; out.push(strings.StringBuilder("str").append("ings").build()); }
    io.println(out.join(","));
    if (true) {
        import mthrow;
        try { mthrow.g(); } catch (Error e) { io.println(errors.frames(e)[0]["file"]); }
    }
    return 0;
}
`

const nestedImportsWant = "minit\n" +
	"mboth,mdec@mdecinner,mfunc,mmethod,mstatic,mclosure,marrow,mif,mloop,mwhile,mtry,mcatch,mfinally,mmatch,mgen,masync,mfrom,mboth,mnested+mdeep,pkgdep+util,strings\n" +
	"src/mthrow.gb\n"

func writeNestedImportsProject(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"geblang.yaml":         "name: app\nversion: 0.0.0\nsource: .\ndependencies:\n  pkgdep:\n    path: ./pkgdep\n",
		"main.gb":              nestedImportsMain,
		"mthrow.gb":            "module mthrow;\nexport func g(): void { throw ValueError(\"thrown\"); }\n",
		"mlazy.gb":             "module mlazy;\nimport mnested;\nexport func v(): string {\n    import mdeep;\n    return mnested.v() + \"+\" + mdeep.v();\n}\n",
		"mdec.gb":              "module mdec;\nexport func tag(callable f): callable {\n    return func(): string {\n        import mdecinner;\n        return f() + \"@\" + mdecinner.v();\n    };\n}\n",
		"pkgdep/geblang.yaml":  "name: pkgdep\nversion: 1.0.0\nsource: src\n",
		"pkgdep/src/pkgdep.gb": "module pkgdep;\nexport func v(): string {\n    import pkgdep.util;\n    return \"pkgdep+\" + util.v();\n}\n",
		"pkgdep/src/util.gb":   "module util;\nexport func v(): string { return \"util\"; }\n",
	}
	for _, m := range []string{"mfunc", "mmethod", "mstatic", "mclosure", "marrow", "mif", "mloop", "mwhile", "mtry", "mcatch", "mfinally", "mmatch", "minit", "mgen", "masync", "mboth", "mnested", "mdeep", "mfrom", "mdecinner"} {
		files[m+".gb"] = "module " + m + ";\nexport func v(): string { return \"" + m + "\"; }\n"
	}
	for rel, content := range files {
		writeFileAll(t, filepath.Join(dir, filepath.FromSlash(rel)), content)
	}
}

// decoyDir holds same-named modules that a built binary must never load.
func decoyDir(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, m := range names {
		writeFileAll(t, filepath.Join(dir, m+".gb"), "module "+m+";\nexport func v(): string { return \"DECOY\"; }\nexport func name(): string { return \"DECOY\"; }\n")
	}
	return dir
}

func runBuilt(t *testing.T, app, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(app, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GEBLANG_PATH="+dir)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestBuild_ImportsInEveryPosition_AreBundledAndRunWithoutTheSource(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	isolatedBytecodeCache(t)
	project := filepath.Join(t.TempDir(), "project")
	writeNestedImportsProject(t, project)
	fromSource := strings.Replace(nestedImportsWant, "src/mthrow.gb", "mthrow.gb", 1)
	for _, args := range [][]string{{"run", "main.gb"}, {"run", "main.gb"}, {"run", "--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != fromSource {
			t.Fatalf("%v from source: %v\n%s", args, err, out)
		}
	}
	app := filepath.Join(t.TempDir(), "app")
	build := exec.Command(bin, "build", "--entry", "main", "--out", app, ".")
	build.Dir = project
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	if err := os.RemoveAll(project); err != nil {
		t.Fatal(err)
	}
	decoys := decoyDir(t, "mfunc", "mgen", "mlazy", "mdeep", "mthrow", "pkgdep", "util", "strings")

	var runs []string
	for _, dir := range []string{t.TempDir(), decoys, decoys} {
		out, err := runBuilt(t, app, dir)
		if err != nil {
			t.Fatalf("built binary in %s: %v\n%s", dir, err, out)
		}
		runs = append(runs, out)
	}

	for i, out := range runs {
		if out != nestedImportsWant {
			t.Errorf("run %d printed\n%s\nwant\n%s", i, out, nestedImportsWant)
		}
	}
}

func buildFails(t *testing.T, bin string, files map[string]string, entry string) (string, bool) {
	t.Helper()
	project := t.TempDir()
	writeTree(t, project, files)
	out := filepath.Join(t.TempDir(), "app")
	cmd := exec.Command(bin, "build", "--entry", entry, "--out", out, ".")
	cmd.Dir = project
	combined, err := cmd.CombinedOutput()
	_, statErr := os.Stat(out)
	return string(combined), err != nil && statErr != nil
}

func TestBuild_ImportOfAMissingModule_FailsTheBuildWhereverItSits(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	cases := map[string]map[string]string{
		"function body": {"main.gb": "module main;\nexport func main(list<string> args): int {\n    if (args.length() > 0) { import ghost; }\n    return 0;\n}\n"},
		"init block":    {"main.gb": "module main;\ninit { import ghost; }\nexport func main(): int { return 0; }\n"},
		"nested chain":  {"main.gb": "module main;\nexport func main(): int { import helper; return 0; }\n", "helper.gb": "module helper;\nfunc later(): void { import ghost; }\n"},
	}

	failures := map[string]string{}
	for name, files := range cases {
		out, failed := buildFails(t, bin, files, "main")
		if !failed || !strings.Contains(out, `"ghost"`) {
			failures[name] = out
		}
	}

	if len(failures) > 0 {
		t.Fatalf("build did not fail on the missing module: %v", failures)
	}
}

func TestBuild_ImportOfABrokenModule_FailsTheBuildWhereverItSits(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	semantic := "module broken;\nexport func name(): string { return 5; }\n"
	parse := "module broken;\nexport func name(): string { return (; }\n"
	cases := map[string]struct {
		files map[string]string
		want  string
	}{
		"top level":           {map[string]string{"main.gb": "module main;\nimport broken;\nexport func main(): int { return 0; }\n", "broken.gb": semantic}, "cannot return int from name returning string"},
		"function body":       {map[string]string{"main.gb": "module main;\nexport func main(list<string> args): int {\n    if (args.length() > 0) { import broken; }\n    return 0;\n}\n", "broken.gb": semantic}, "cannot return int from name returning string"},
		"function body parse": {map[string]string{"main.gb": "module main;\nexport func main(): int { import broken; return 0; }\n", "broken.gb": parse}, "expected expression"},
		"init block":          {map[string]string{"main.gb": "module main;\ninit { import broken; }\nexport func main(): int { return 0; }\n", "broken.gb": semantic}, "cannot return int from name returning string"},
		"nested chain":        {map[string]string{"main.gb": "module main;\nexport func main(): int { import helper; return 0; }\n", "helper.gb": "module helper;\nfunc later(): void { import broken; }\n", "broken.gb": semantic}, "cannot return int from name returning string"},
	}

	failures := map[string]string{}
	for name, c := range cases {
		out, failed := buildFails(t, bin, c.files, "main")
		if !failed || !strings.Contains(out, c.want) || !strings.Contains(out, "broken.gb:2:") {
			failures[name] = out
		}
	}

	if len(failures) > 0 {
		t.Fatalf("build did not fail on the broken module: %v", failures)
	}
}

func TestBuild_ServeFolderPageImportingInsideHandle_IsBundled(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := filepath.Join(t.TempDir(), "site")
	writeFileAll(t, filepath.Join(site, "index.gb"), "import http;\nexport func handle(Request req): Response {\n    import _lib.greet as greet;\n    return http.response(greet.text());\n}\n")
	writeFileAll(t, filepath.Join(site, "_lib", "greet.gb"), "module _lib.greet;\nexport func text(): string { return \"bundled greeting\"; }\n")
	out := filepath.Join(t.TempDir(), "site")
	if data, err := exec.Command(bin, "build", "--serve", "--out", out, site).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	if err := os.RemoveAll(site); err != nil {
		t.Fatal(err)
	}
	decoys := t.TempDir()
	writeFileAll(t, filepath.Join(decoys, "_lib", "greet.gb"), "module _lib.greet;\nexport func text(): string { return \"DECOY\"; }\n")
	t.Chdir(decoys)
	t.Setenv("GEBLANG_PATH", decoys)

	p := startServe(t, out, "--port", "0")
	status, body, _ := fetch(t, "GET", "http://"+p.awaitListeners(1, 1)["http"]+"/", "")
	p.terminate()

	if status != 200 || body != "bundled greeting" {
		t.Fatalf("built server: %d %q\n%s", status, body, p.stderrText())
	}
}

func TestBuild_ServeEntryImportingInsideHandle_IsBundled(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	project := filepath.Join(t.TempDir(), "project")
	writeFileAll(t, filepath.Join(project, "site.gb"), "import http;\nexport func handle(Request req): Response {\n    import greet;\n    return http.response(greet.text());\n}\n")
	writeFileAll(t, filepath.Join(project, "greet.gb"), "module greet;\nexport func text(): string { return \"bundled greeting\"; }\n")
	out := filepath.Join(t.TempDir(), "site")
	if data, err := exec.Command(bin, "build", "--serve", "--entry", "site", "--out", out, project).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	if err := os.RemoveAll(project); err != nil {
		t.Fatal(err)
	}
	decoys := t.TempDir()
	writeFileAll(t, filepath.Join(decoys, "greet.gb"), "module greet;\nexport func text(): string { return \"DECOY\"; }\n")
	t.Chdir(decoys)
	t.Setenv("GEBLANG_PATH", decoys)

	p := startServe(t, out, "--port", "0")
	status, body, _ := fetch(t, "GET", "http://"+p.awaitListeners(1, 1)["http"]+"/", "")
	p.terminate()

	if status != 200 || body != "bundled greeting" {
		t.Fatalf("built server: %d %q\n%s", status, body, p.stderrText())
	}
}

func writeFileAll(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, content)
}

func TestBuild_ServeFolderPageImportingABrokenModuleInsideHandle_FailsTheBuild(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := t.TempDir()
	writeTree(t, site, map[string]string{
		"index.gb":      "import http;\nexport func handle(Request req): Response {\n    import _lib.greet as greet;\n    return http.response(greet.text());\n}\n",
		"_lib/greet.gb": "module _lib.greet;\nexport func text(): string { return 5; }\n",
	})
	out := filepath.Join(t.TempDir(), "site")

	data, err := exec.Command(bin, "build", "--serve", "--out", out, site).CombinedOutput()

	if _, statErr := os.Stat(out); err == nil || statErr == nil || !strings.Contains(string(data), "cannot return int from text returning string") {
		t.Fatalf("build --serve: %v\n%s", err, data)
	}
}
