package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const jsonEnumE2EDonor = `module palette;
import json;

export enum Tone: string {
    Light = "light",
    Dark = "dark"
}

export class Swatch {
    Tone tone = Tone.Light;
}

export func parse(string text, any target): any {
    return json.parseAs(text, target);
}
`

const jsonEnumE2EBody = `
enum Size { Small, Large }

class Shade extends palette.Swatch {
    list<Size> sizes = [];
}
`

const jsonEnumE2ERun = `    let shade = palette.parse("{\"tone\":\"dark\",\"sizes\":[\"Large\"]}", Shade);
    io.println("${shade.tone} ${shade.sizes}");
    io.println(json.stringify(shade));
`

const jsonEnumE2EWant = "Tone.Dark [Size.Large]\n{\"sizes\":[\"Large\"],\"tone\":\"dark\"}"

func writeJSONEnumFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestJSONEnumFieldsCachedRun covers a fresh and a .gbc-cached run of an entry script.
func TestJSONEnumFieldsCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeJSONEnumFile(t, dir, "palette.gb", jsonEnumE2EDonor)
	writeJSONEnumFile(t, dir, "main.gb", "import io;\nimport json;\nimport palette;\n"+jsonEnumE2EBody+
		"func main(): void {\n"+jsonEnumE2ERun+"}\nmain();\n")
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != jsonEnumE2EWant {
			t.Fatalf("run %d output = %q, want %q", run, got, jsonEnumE2EWant)
		}
	}
}

// TestJSONEnumFieldsBuiltBinary covers a geblang build binary.
func TestJSONEnumFieldsBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeJSONEnumFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeJSONEnumFile(t, dir, "palette.gb", jsonEnumE2EDonor)
	writeJSONEnumFile(t, dir, "app.gb", "module app;\nimport io;\nimport json;\nimport palette;\n"+jsonEnumE2EBody+
		"export func main(): int {\n"+jsonEnumE2ERun+"    return 0;\n}\n")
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
	if got := strings.TrimSpace(string(combined)); got != jsonEnumE2EWant {
		t.Errorf("built binary output = %q, want %q", got, jsonEnumE2EWant)
	}
}
