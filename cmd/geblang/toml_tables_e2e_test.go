package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const tomlTablesE2EDonor = `module tomldonor;
import toml;

export class Part {
    int v = 0;
}

export class Bin {
    list<Part> parts = [];
}

export func parse(string text, any target): any {
    return toml.parseAs(text, target);
}
`

const tomlTablesE2EBody = `
class Leaf {
    string name = "";
}

class Shelf extends tomldonor.Bin {
    list<list<Leaf>> rows = [];
    dict<string, list<Leaf>> byKey = {};
}
`

const tomlTablesE2ERun = `    let a = Leaf();
    a.name = "a";
    let p = tomldonor.Part();
    p.v = 9;
    let s = Shelf();
    s.rows = [[a]];
    s.byKey = {"k": [a]};
    s.parts = [p];
    let back = tomldonor.parse(toml.stringify(s), Shelf);
    io.println("${reflect.className(back.rows[0][0])} ${reflect.className(back.byKey["k"][0])} ${back.parts[0].v}");
    io.println("${toml.parse("zeta = 1\nalpha = 2\n[[arr]]\nz = 1\na = 2\n")}");
`

const tomlTablesE2EWant = "Leaf Leaf 9\n{\"zeta\": 1, \"alpha\": 2, \"arr\": [{\"z\": 1, \"a\": 2}]}"

const tomlTablesE2EImports = "import io;\nimport toml;\nimport reflect;\nimport tomldonor;\n"

// TestTOMLTablesCachedRun covers a fresh and a .gbc-cached run of an entry script.
func TestTOMLTablesCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "tomldonor.gb", tomlTablesE2EDonor)
	writeXMLDictFile(t, dir, "main.gb", tomlTablesE2EImports+tomlTablesE2EBody+
		"func main(): void {\n"+tomlTablesE2ERun+"}\nmain();\n")
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != tomlTablesE2EWant {
			t.Fatalf("run %d output = %q, want %q", run, got, tomlTablesE2EWant)
		}
	}
}

// TestTOMLTablesBuiltBinary covers a geblang build binary.
func TestTOMLTablesBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeXMLDictFile(t, dir, "tomldonor.gb", tomlTablesE2EDonor)
	writeXMLDictFile(t, dir, "app.gb", "module app;\n"+tomlTablesE2EImports+tomlTablesE2EBody+
		"export func main(): int {\n"+tomlTablesE2ERun+"    return 0;\n}\n")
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
	if got := strings.TrimSpace(string(combined)); got != tomlTablesE2EWant {
		t.Errorf("built binary output = %q, want %q", got, tomlTablesE2EWant)
	}
}
