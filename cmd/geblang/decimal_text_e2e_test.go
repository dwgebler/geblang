package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const decimalTextE2EDonor = `module decdonor;
import toml;

export class Price {
    decimal amount = 0;
    dict<string, list<decimal>> history = {};
}

export func parse(string text, any target): any {
    return toml.parseAs(text, target);
}
`

const decimalTextE2EBody = `
class Tagged extends decdonor.Price {
    ?decimal tax = null;
    list<decimal> extra = [];
}
`

const decimalTextE2ERun = `    let t = Tagged();
    t.amount = 12345678901234567890.123456789;
    t.history = {"q": [0.1, 0.2]};
    t.tax = 0.07;
    t.extra = [1.5];
    let y = yaml.parseAs(yaml.stringify(t), Tagged);
    let back = decdonor.parse(toml.stringify(y), Tagged);
    io.println("${back.amount} ${back.history} ${back.tax} ${back.extra} ${back.history["q"][0] + back.history["q"][1] == 0.3}");
`

const decimalTextE2EWant = "12345678901234567890.123456789 {\"q\": [0.1, 0.2]} 0.07 [1.5] true"

const decimalTextE2EImports = "import io;\nimport yaml;\nimport toml;\nimport decdonor;\n"

// TestDecimalTextCachedRun covers a fresh and a .gbc-cached run of an entry script.
func TestDecimalTextCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "decdonor.gb", decimalTextE2EDonor)
	writeXMLDictFile(t, dir, "main.gb", decimalTextE2EImports+decimalTextE2EBody+
		"func main(): void {\n"+decimalTextE2ERun+"}\nmain();\n")
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != decimalTextE2EWant {
			t.Fatalf("run %d output = %q, want %q", run, got, decimalTextE2EWant)
		}
	}
}

// TestDecimalTextBuiltBinary covers a geblang build binary.
func TestDecimalTextBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeXMLDictFile(t, dir, "decdonor.gb", decimalTextE2EDonor)
	writeXMLDictFile(t, dir, "app.gb", "module app;\n"+decimalTextE2EImports+decimalTextE2EBody+
		"export func main(): int {\n"+decimalTextE2ERun+"    return 0;\n}\n")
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
	if got := strings.TrimSpace(string(combined)); got != decimalTextE2EWant {
		t.Errorf("built binary output = %q, want %q", got, decimalTextE2EWant)
	}
}
