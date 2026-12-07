package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fieldDefaultCopiesDonor = `module stores;

export class Store {
    list<string> keys = [];
    dict<string, int> hits = {};
    int limit = 10;
    func Store() {}
}

export class Sub extends Store {
    set<int> seen = {};
    func Sub() { parent(); }
}

export class Holder<T> {
    T value = 1;
    list<T> items = [];
    func Holder() {}
}

export func pushAny(any target, any value): string {
    try {
        target.push(value);
        return "ok";
    } catch (TypeError e) {
        return e.message;
    }
}
`

const fieldDefaultCopiesClasses = `class Local extends d.Store {
    list<int> more = [];
    func Local() { parent(); }
}
`

const fieldDefaultCopiesRun = `    let a = d.Sub();
    let b = d.Sub();
    a.keys.push("k");
    a.hits["x"] = 1;
    a.seen.add(3);
    io.println("${b.keys} ${b.hits} ${b.seen.length()} ${b.limit} ${d.pushAny(b.keys, 1)}");
    let l1 = Local();
    let l2 = Local();
    l1.more.push(1);
    l1.keys.push("z");
    io.println("${l2.more} ${l2.keys} ${d.pushAny(l2.more, "s")}");
    for (int i = 0; i < 2; i++) {
        try {
            let bad = d.Holder<string>();
            io.println(bad.value);
        } catch (TypeError e) {
            io.println(e.message);
        }
        let h = d.Holder<int>();
        io.println("${h.value} ${d.pushAny(h.items, "x")}");
    }
`

const fieldDefaultCopiesWant = `[] {} 0 10 cannot push int to list<string>
[] [] cannot push string to list<int>
cannot assign int to T (string) field Holder.value
1 cannot push string to list<int>
cannot assign int to T (string) field Holder.value
1 cannot push string to list<int>`

func writeFieldDefaultCopiesFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestFieldDefaultCopiesScriptRuns covers a cold VM run, a .gbc-cached run and the evaluator.
func TestFieldDefaultCopiesScriptRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFieldDefaultCopiesFile(t, dir, "stores.gb", fieldDefaultCopiesDonor)
	writeFieldDefaultCopiesFile(t, dir, "main.gb", "import io;\nimport stores as d;\n\n"+fieldDefaultCopiesClasses+"\nfunc main(): void {\n"+fieldDefaultCopiesRun+"}\nmain();\n")
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != fieldDefaultCopiesWant {
			t.Fatalf("%v output = %q, want %q", args, got, fieldDefaultCopiesWant)
		}
	}
}

// TestFieldDefaultCopiesBuiltBinary covers a geblang build binary.
func TestFieldDefaultCopiesBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFieldDefaultCopiesFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeFieldDefaultCopiesFile(t, dir, "stores.gb", fieldDefaultCopiesDonor)
	writeFieldDefaultCopiesFile(t, dir, "app.gb", "module app;\nimport io;\nimport stores as d;\n\n"+fieldDefaultCopiesClasses+"\nexport func main(): int {\n"+fieldDefaultCopiesRun+"    return 0;\n}\n")
	out := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, ".")
	build.Dir = dir
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build failed: %v\n%s", err, combined)
	}
	run := exec.Command(out)
	run.Dir = t.TempDir()
	combined, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("run built binary: %v\n%s", err, combined)
	}
	if got := strings.TrimSpace(string(combined)); got != fieldDefaultCopiesWant {
		t.Errorf("built binary output = %q, want %q", got, fieldDefaultCopiesWant)
	}
}
