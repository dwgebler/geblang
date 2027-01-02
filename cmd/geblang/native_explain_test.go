package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const explainedApp = `module app;
import io;
import async;
import parts;

class Point {
    int x;
    func Point(int x) { this.x = x; }
}

func sum(int n): int {
    int total = 0;
    for (int i = 0; i < n; i++) { total = total + i; }
    return total;
}

func guarded(int n): int {
    int total = 0;
    for (int i = 0; i < n; i++) {
        try { total = total + sum(i); } catch (Error e) { total = 0; }
    }
    return total;
}

async func later(int n): int { return sum(n); }

func counted(int n): generator<int> {
    for (int i = 0; i < n; i++) { yield i; }
}

export func main() {
    io.println("${sum(10)} ${guarded(5)} ${await later(4)} ${[n for n in counted(3)]} ${parts.twice(3)} ${Point(2).x}");
}
`

func TestBuild_NativeExplain_ListsWhatRunsOnTheVM(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.gb"), explainedApp)
	writeFile(t, filepath.Join(dir, "parts.gb"), "module parts;\nexport func twice(int n): int { return n * 2; }\n")

	text, err := exec.Command(bin, "build", "--native", "--explain", "--entry", "app", dir).CombinedOutput()

	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	for _, want := range []string{"app.gb\n", "counted (line 28) compiled, except\n    line 28: yield\n", "later (line 25) runs on the VM: no loop or calculation worth compiling\n", "8 functions: 6 compiled completely, 1 in part, 1 run on the VM\n"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Count(string(text), "counted (") != 1 {
		t.Errorf("counted is not listed once in\n%s", text)
	}
	for _, compiled := range []string{"  sum ", "guarded", "parts.gb", "twice"} {
		if strings.Contains(string(text), compiled) {
			t.Errorf("%q is listed in\n%s", compiled, text)
		}
	}
}

func TestBuild_NativeExplain_ScriptWithLoop_ListsTheTopLevel(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "job.gb"), "import io;\nint n = 0;\nfor (int i = 0; i < 3; i++) {\n    try { n = n * 3 + i * i - 1; } catch (Error e) {}\n}\nio.println(n);\n")

	text, err := exec.Command(bin, "build", "--native", "--explain", "--entry", "job", dir).CombinedOutput()

	want := "job.gb\n  top level (line 2) compiled, except\n    line 4: try\n1 function: 0 compiled completely, 1 in part, 0 run on the VM\n"
	if err != nil || string(text) != want {
		t.Errorf("%v\n%s\nwant\n%s", err, text, want)
	}
}

func TestBuildNative_KeepsLimitsAndRestrictedMode(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping native build e2e in -short mode")
	}
	bin := geblangWithSource(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.gb"), `import io;
import sys;
export func main(list<string> args) {
    if (args.length() > 0) { io.println(sys.getenv("HOME")); }
    int n = 0;
    while (true) { n = (n + 1) % 1000; }
}
`)
	out := filepath.Join(dir, "app"+executableSuffix())
	if text, err := nativeBuildCommand(bin, "--max-time", "1s", "--restrict", "pure", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}

	spun, spunErr := exec.Command(out).CombinedOutput()
	denied, deniedErr := exec.Command(out, "x").CombinedOutput()

	if exitStatus(spunErr) != 120 || !strings.Contains(string(spun), "time") {
		t.Errorf("without end: exit %v\n%s", spunErr, spun)
	}
	if exitStatus(deniedErr) != 1 || !strings.Contains(string(denied), "restricted mode") {
		t.Errorf("sys.getenv: exit %v\n%s", deniedErr, denied)
	}
}
