package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const requestExportsMain = `module main;
import io;
import http;
import request_exports_donor as lib;
from request_exports_donor import tick, wrapped, TOCK, dig;

func handler(dict<string, any> request): dict<string, any> {
    import request_exports_late_donor as late;
    lib.items.push(2);
    lib.box.bump();
    let calls = [lib.TOCK(), TOCK(), lib.tick(), tick(), lib.grow(), lib.add("ab"), dig("abc"), late.TOCK()];
    return {"status": 200, "body": "${calls} ${lib.wrapped()} ${wrapped()} ${late.wrapped()} ${lib.state()}"};
}

export func main(): void {
    let server = http.listen("127.0.0.1:0", handler);
    let url = "http://" + http.serverAddr(server);
    io.println(http.get(url).text());
    io.println(http.get(url).text());
    http.close(server);
    io.println("${lib.state()} ${TOCK()} ${tick()} ${wrapped()}");
}
`

const requestExportsPage = `[1, 2, 1, 2, 2, 2, 3, 1] 3/1/1 4/2/2 late/1/1 [1, 2] {"in": [1, "ab"]} 1 2[1, 2] 4 0[] 0[] 3[1]` + "\n"

const requestExportsOutput = requestExportsPage + requestExportsPage + `[1] {"in": [1]} 1 0[] 0 0[] 0[] 0[1] 1 1 1/1/1` + "\n"

func TestRequestExports_StayInTheRequest_AcrossRuntimePaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{"geblang.yaml": "name: request_exports\n", "main.gb": requestExportsMain}
	for _, name := range []string{"request_exports_donor.gb", "request_exports_leaf_donor.gb", "request_exports_late_donor.gb"} {
		source, err := os.ReadFile(filepath.Join("../../tests/crossmodule", name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(source)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(label, executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		got, err := cmd.CombinedOutput()
		if err != nil || string(got) != requestExportsOutput {
			t.Fatalf("%s: %v\n%s", label, err, got)
		}
	}

	run("cold VM", bin, "main.gb")
	if _, err := os.Stat(cacheRoot); err != nil {
		t.Fatal(err)
	}
	run("cached VM", bin, "main.gb")
	run("evaluator", bin, "--disable-vm", "main.gb")
	out := filepath.Join(dir, "request-exports")
	if got, err := exec.Command(bin, "build", "--entry", "main", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, got)
	}
	run("built binary", out)
}
