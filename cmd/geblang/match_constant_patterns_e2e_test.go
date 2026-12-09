package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatchConstantPatterns_AcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: app\nversion: 0.0.0\n")
	write("mcpdonor.gb", `module mcpdonor;
export const string REQUEST_CHANGES = "rc";
export class Finding {}
export enum Res { Ok(string), Err(string) }
export type Num = int | float;
`)
	write("app.gb", `module app;
import io;
import mcpdonor;
import datetime;
from mcpdonor import Num;
const string RED = "red";
const string GREEN = "green";
class Verdict { static const string OK = "ok"; }
export func main(): int {
    io.println(match ("red") { case RED => "const"; default => "miss"; });
    io.println(match ("green") { case "x" | RED | GREEN => "alternates"; default => "miss"; });
    io.println(match ("ok") { case Verdict.OK => "static"; default => "miss"; });
    io.println(match ("rc") { case mcpdonor.REQUEST_CHANGES => "imported const"; default => "miss"; });
    io.println(match (mcpdonor.Finding()) { case mcpdonor.Finding => "imported class"; default => "miss"; });
    io.println(match (mcpdonor.Res.Err("e")) { case mcpdonor.Res.Ok => "miss"; case mcpdonor.Res.Err => "imported variant"; default => "miss"; });
    io.println(match (3) { case mcpdonor.Num => "imported alias"; default => "miss"; });
    io.println(match (3) { case Num => "from-import alias"; default => "miss"; });
    io.println(match (datetime.Instant(0)) { case datetime.Instant => "native class"; default => "miss"; });
    return 0;
}
`)
	want := "const\nalternates\nstatic\nimported const\nimported class\nimported variant\nimported alias\nfrom-import alias\nnative class\n"

	for i := 0; i < 2; i++ {
		run := exec.Command(bin, "run", "app.gb")
		run.Dir = dir
		out, err := run.CombinedOutput()
		if err != nil || string(out) != want {
			t.Fatalf("run %d: %v\n%q, want %q", i, err, out, want)
		}
	}
	built := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", built, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, out)
	}
	run := exec.Command(built)
	run.Dir = t.TempDir()
	out, err := run.CombinedOutput()

	if err != nil || string(out) != want {
		t.Fatalf("built binary: %v\n%q, want %q", err, out, want)
	}
}

func TestMatchUnknownCaseName_FailsRunAndBuild(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "geblang.yaml"), []byte("name: app\nversion: 0.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "module app;\nimport io;\nexport func main(): int {\n    io.println(match (\"x\") { case NoSuchThing => \"a\"; default => \"b\"; });\n    return 0;\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "app.gb"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	const message = `unknown type or value "NoSuchThing" in case pattern`

	run := exec.Command(bin, "run", "app.gb")
	run.Dir = dir
	runOut, runErr := run.CombinedOutput()
	build := exec.Command(bin, "build", "--entry", "app", "--out", filepath.Join(dir, "out", "app"), ".")
	build.Dir = dir
	buildOut, buildErr := build.CombinedOutput()

	if runErr == nil || !strings.Contains(string(runOut), message) {
		t.Fatalf("run: err %v, output %q, want failure mentioning %q", runErr, runOut, message)
	}
	if buildErr == nil || !strings.Contains(string(buildOut), message) {
		t.Fatalf("build: err %v, output %q, want failure mentioning %q", buildErr, buildOut, message)
	}
}
