package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const importedNamedE2EDonor = `module nameddonor;
export class Box {
    int size;
    func Box(int size, string tag = "t") { this.size = size; }
}
export func make(int x, string label = "a"): string { return "${label}${x}"; }
`

func TestImportedNamedCallsCheckedOnEveryRunPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: app\nversion: 0.0.0\n")
	write("nameddonor.gb", importedNamedE2EDonor)
	write("app.gb", `module app;
import io;
import nameddonor as d;
from nameddonor import make, Box;
export func main(): int {
    io.println(d.make(label: "b", x: 2));
    io.println(make(x: 3));
    io.println(Box(size: 4).size);
    return 0;
}
`)
	write("runner.gb", "import app;\napp.main();\n")
	cacheEnv := append(os.Environ(), "XDG_CACHE_HOME="+filepath.Join(t.TempDir(), "cache"))
	const want = "b2\na3\n4\n"
	for run := 0; run < 2; run++ {
		for _, mode := range [][]string{{"run"}, {"run", "--disable-vm"}} {
			cmd := exec.Command(bin, append(mode, filepath.Join(project, "runner.gb"))...)
			cmd.Env = cacheEnv
			if out, err := cmd.CombinedOutput(); err != nil || string(out) != want {
				t.Fatalf("run %d %v: %v, output %q", run+1, mode, err, out)
			}
		}
	}
	executable := filepath.Join(project, "app-bin")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = project
	build.Env = cacheEnv
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	if out, err := exec.Command(executable).CombinedOutput(); err != nil || string(out) != want {
		t.Fatalf("built app: %v, output %q", err, out)
	}

	write("bad.gb", `module bad;
import io;
import nameddonor as d;
from nameddonor import Box;
export func main(): int {
    io.println(d.make(labl: "b", x: 2));
    io.println(Box(size: "x").size);
    return 0;
}
`)
	for _, mode := range [][]string{{"run"}, {"run", "--disable-vm"}, {"check"}} {
		cmd := exec.Command(bin, append(mode, filepath.Join(project, "bad.gb"))...)
		cmd.Env = cacheEnv
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "no matching overload for d.make: got (labl: string, x: int)") {
			t.Fatalf("%v accepted a named call no imported overload binds: %v\n%s", mode, err, out)
		}
	}
	badBuild := exec.Command(bin, "build", "--entry", "bad", "--out", filepath.Join(project, "bad-bin"), ".")
	badBuild.Dir = project
	badBuild.Env = cacheEnv
	if out, err := badBuild.CombinedOutput(); err == nil || !strings.Contains(string(out), "no matching overload for") {
		t.Fatalf("build accepted a named call no imported overload binds: %v\n%s", err, out)
	}
}
