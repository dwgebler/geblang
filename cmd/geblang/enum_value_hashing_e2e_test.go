package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const enumHashingDonor = `module roles;

export enum Role { Admin, User }
export enum Shape { Circle(int), Rect(int, int) }

export func admin(): Role { return Role.Admin; }
export func roles(): set<Role> { return {Role.Admin, Role.User, Role.Admin}; }
export func lookup(dict<Shape, string> names, Shape shape): ?string { return names.get(shape); }
`

const enumHashingTwin = `module twin;

export enum Role { Admin, User }
`

const enumHashingRun = `    let all = [Role.Admin, r.Role.Admin, r.admin(), Role.User] as set;
    dict<Shape, string> names = {Shape.Circle(1): "one"};
    names[r.Shape.Circle(1)] = "uno";
    let mixed = {Role.Admin, twin.Role.Admin, r.admin()};
    io.println("${all.length()} ${r.roles().contains(Role.Admin)} ${names.length()} ${r.lookup(names, Shape.Circle(1))} ${mixed.length()}");
`

const enumHashingWant = `2 true 1 uno 2`

const enumHashingImports = "import io;\nimport roles as r;\nimport twin;\nfrom roles import Role, Shape;\n\n"

func writeEnumHashingFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestEnumValueHashingScriptRuns covers a cold VM run, a .gbc-cached run and the evaluator.
func TestEnumValueHashingScriptRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeEnumHashingFile(t, dir, "roles.gb", enumHashingDonor)
	writeEnumHashingFile(t, dir, "twin.gb", enumHashingTwin)
	writeEnumHashingFile(t, dir, "main.gb", enumHashingImports+"func main(): void {\n"+enumHashingRun+"}\nmain();\n")
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != enumHashingWant {
			t.Fatalf("%v output = %q, want %q", args, got, enumHashingWant)
		}
	}
}

// TestEnumValueHashingBuiltBinary covers a geblang build binary.
func TestEnumValueHashingBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeEnumHashingFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeEnumHashingFile(t, dir, "roles.gb", enumHashingDonor)
	writeEnumHashingFile(t, dir, "twin.gb", enumHashingTwin)
	writeEnumHashingFile(t, dir, "app.gb", "module app;\n"+enumHashingImports+"export func main(): int {\n"+enumHashingRun+"    return 0;\n}\n")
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
	if got := strings.TrimSpace(string(combined)); got != enumHashingWant {
		t.Errorf("built binary output = %q, want %q", got, enumHashingWant)
	}
}
