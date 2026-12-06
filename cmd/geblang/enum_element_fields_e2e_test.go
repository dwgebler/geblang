package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const enumElementFieldsDonor = `module swatches;

export enum Colour { Red, Blue }

export class Box<T> {
    ?T item = null;
}

export class Palette {
    list<Colour> colours = [];
    dict<Colour, int> counts = {};
    dict<string, list<Colour>> groups = {};
    Box<Colour> box = Box<Colour>();
}

export class Sub extends Palette {
    Colour[] extra = [];
}
`

const enumElementFieldsRun = `    let p = s.Sub();
    p.colours = [s.Colour.Blue];
    p.counts = {s.Colour.Red: 2};
    p.groups = {"g": [s.Colour.Blue]};
    p.extra = [s.Colour.Red];
    p.box = s.Box<s.Colour>();
    p.colours.push(s.Colour.Red);
    io.println("${p.colours} ${p.counts} ${p.groups} ${p.extra}");
`

const enumElementFieldsWant = `[Colour.Blue, Colour.Red] {Colour.Red: 2} {"g": [Colour.Blue]} [Colour.Red]`

func writeEnumElementFieldsFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestEnumElementFieldsScriptRuns covers a cold VM run, a .gbc-cached run and the evaluator.
func TestEnumElementFieldsScriptRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeEnumElementFieldsFile(t, dir, "swatches.gb", enumElementFieldsDonor)
	writeEnumElementFieldsFile(t, dir, "main.gb", "import io;\nimport swatches as s;\n\nfunc main(): void {\n"+enumElementFieldsRun+"}\nmain();\n")
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != enumElementFieldsWant {
			t.Fatalf("%v output = %q, want %q", args, got, enumElementFieldsWant)
		}
	}
}

// TestEnumElementFieldsBuiltBinary covers a geblang build binary.
func TestEnumElementFieldsBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeEnumElementFieldsFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeEnumElementFieldsFile(t, dir, "swatches.gb", enumElementFieldsDonor)
	writeEnumElementFieldsFile(t, dir, "app.gb", "module app;\nimport io;\nimport swatches as s;\n\nexport func main(): int {\n"+enumElementFieldsRun+"    return 0;\n}\n")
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
	if got := strings.TrimSpace(string(combined)); got != enumElementFieldsWant {
		t.Errorf("built binary output = %q, want %q", got, enumElementFieldsWant)
	}
}
