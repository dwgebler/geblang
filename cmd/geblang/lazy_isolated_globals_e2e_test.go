package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const lazyIsolatedGlobalsMain = `module main;
import io;
import http;
import data;
from data import table;

let big = [];
init {
    for (i in 0..<20000) {
        big.push(i);
    }
}
let shared = [1, 2];
let alias = shared;
int hits = 0;
class Counter {
    int n = 0;
    func Counter() {}
    func bump(): int {
        this.n = this.n + 1;
        return this.n;
    }
}
let counter = Counter();
let boundBump = counter.bump;

func handler(dict<string, any> req): dict<string, any> {
    let path = req["path"] as string;
    let body = "ok";
    if (path == "/write") {
        hits = hits + 1;
        alias.push(hits);
        body = "${hits} ${shared} ${counter.bump()} ${boundBump()}";
    } else if (path == "/module") {
        body = "${data.poke()} ${data.size()} ${table.length()}";
    } else if (path == "/big") {
        big.push(1);
        body = "${big.length()}";
    }
    return {"status": 200, "body": body, "headers": {}};
}

export func main(): void {
    let server = http.listen("127.0.0.1:0", handler);
    let base = "http://" + http.serverAddr(server);
    for (p in ["/untouched", "/write", "/write", "/module", "/module", "/big", "/big"]) {
        io.println("${p}: ${http.get(base + p).text()}");
    }
    http.close(server);
    io.println("program: ${hits} ${shared} ${counter.n} ${data.size()} ${table.length()} ${big.length()}");
}
`

const lazyIsolatedGlobalsData = `module data;
export let table = [10, 20, 30];
let hidden = [1, 2, 3, 4];
export func poke(): int {
    table.push(40);
    hidden.push(5);
    return table.length() + hidden.length();
}
export func size(): int {
    return table.length() + hidden.length();
}
`

const lazyIsolatedGlobalsOutput = "/untouched: ok\n" +
	"/write: 1 [1, 2, 1] 1 2\n" +
	"/write: 1 [1, 2, 1] 1 2\n" +
	"/module: 9 9 4\n" +
	"/module: 9 9 4\n" +
	"/big: 20001\n" +
	"/big: 20001\n" +
	"program: 0 [1, 2] 0 7 3 20000\n"

func TestIsolatedHandler_GlobalsCopiedOnFirstUse_AcrossRuntimePaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, content := range map[string]string{
		"geblang.yaml": "name: lazy_isolated_globals\n",
		"main.gb":      lazyIsolatedGlobalsMain,
		"data.gb":      lazyIsolatedGlobalsData,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(label, executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		got, err := cmd.CombinedOutput()
		if err != nil || string(got) != lazyIsolatedGlobalsOutput {
			t.Fatalf("%s: %v\n%s", label, err, got)
		}
	}

	run("cold VM", bin, "main.gb")
	if _, err := os.Stat(cacheRoot); err != nil {
		t.Fatal(err)
	}
	run("cached VM", bin, "main.gb")
	run("evaluator", bin, "--disable-vm", "main.gb")
	out := filepath.Join(dir, "lazy-probe")
	if got, err := exec.Command(bin, "build", "--entry", "main", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, got)
	}
	run("built binary", out)
}
