package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTypeNamesKeepTheirModuleAcrossCachedAndBuiltExecution(t *testing.T) {
	// Arrange
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	write := func(name, source string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(project, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: typeidentity\nversion: 0.0.0\n")
	write("two.gb", "module two;\nexport class Item {}\n")
	write("donor.gb", "module donor;\nimport http;\nimport two;\nexport type Req = http.Request;\nexport type Item = two.Item;\n"+
		"export func item(): any { return two.Item(); }\n")
	write("app.gb", `module app;
import donor as d;
import http as nh;
import io;
import two as one;
import web.http as http;
type Local = d.Req;
func pick(Local r): string { return "native"; }
func pick(http.Request r): string { return "web"; }
class Holder { static ?d.Req shared = null; list<d.Item> items = []; }
export func main(): void {
    any native = nh.Request({"path": "/"});
    any web = http.Request({"path": "/"});
    io.println("${pick(native)} ${pick(web)} ${web instanceof d.Req} ${native instanceof d.Req}");
    Holder.shared = native;
    try { Holder.shared = web; io.println("accepted"); } catch (TypeError e) { io.println("rejected"); }
    let h = Holder();
    h.items = [d.item()];
    try { h.items = [one.Item() as any]; io.println("same module"); } catch (TypeError e) { io.println("other module"); }
    io.println(d.item() instanceof one.Item);
}
`)
	write("runner.gb", "import app;\napp.main();\n")
	run := func(want, path string, args ...string) {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = project
		if output, err := cmd.CombinedOutput(); err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s\nwant:\n%s", cmd.Args, err, output, want)
		}
	}
	want := "native web false true\nrejected\nsame module\ntrue\n"

	// Act and assert
	run(want, bin, "run", "runner.gb")
	if files, err := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc")); err != nil || len(files) == 0 {
		t.Fatalf("cache files=%v, error=%v", files, err)
	}
	run(want, bin, "run", "runner.gb")
	run(want, bin, "--disable-vm", "runner.gb")

	// A new module takes the name app.gb uses as an alias, and the exported type moves to it.
	write("one.gb", "module one;\nexport class Item {}\n")
	write("donor.gb", "module donor;\nimport http;\nimport one;\nexport type Req = http.Request;\nexport type Item = one.Item;\n"+
		"export func item(): any { return one.Item(); }\n")
	want = "native web false true\nrejected\nother module\nfalse\n"
	run(want, bin, "run", "runner.gb")
	run(want, bin, "run", "runner.gb")
	run(want, bin, "--disable-vm", "runner.gb")
	built := filepath.Join(t.TempDir(), "typeidentity")
	build := exec.Command(bin, "build", "--entry", "app", "--out", built, ".")
	build.Dir = project
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	run(want, built)
}
