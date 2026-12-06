package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReflectResolveClass_AcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "rcapp"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: resolveclass\nversion: 0.0.1\n",
		"rcapp/tasks.gb": `module rcapp.tasks;
export class Task {}
export class Page<T> {
    list<T> items = [];
}
`,
		"rcdonor.gb": `module rcdonor;
import rcapp.tasks as t;
from rcapp.tasks import Page, Task as Job;
export func handler(t.Task task): Page<t.Task> {
    return Page<t.Task>();
}
export class Base {
    func show(t.Task task): void {}
}
`,
		"rcchild.gb": `module rcchild;
import rcdonor;
export class Child extends rcdonor.Base {}
`,
		"app.gb": `module app;
import io;
import reflect;
import rcdonor;
import rcchild;
export func main(list<string> args): int {
    io.println(reflect.resolveClass(rcdonor.handler, "t.Task"));
    io.println(reflect.resolveClass(rcdonor.handler, "Job"));
    io.println(reflect.resolveClass(rcdonor.handler, "Page"));
    io.println(reflect.resolveClass(rcdonor.handler, "rcapp.tasks.Task"));
    io.println(reflect.resolveClass(rcdonor.handler, "Page<t.Task>"));
    io.println(reflect.resolveClass(reflect.method(rcchild.Child, "show"), "t.Task"));
    io.println(reflect.resolveClass(rcchild.Child(), "t.Task"));
    io.println(reflect.resolveClass(rcdonor.Base, "t.Task") == reflect.parameters(rcdonor.handler)[0]["class"]);
    return 0;
}
`,
	})
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		return string(out)
	}
	out := filepath.Join(dir, "resolveclass")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}

	results := map[string]string{
		"cold VM":      run(bin, "-m", "app"),
		"cached VM":    run(bin, "-m", "app"),
		"evaluator":    run(bin, "--disable-vm", "-m", "app"),
		"built binary": run(out),
	}

	want := "<class Task>\n<class Task>\n<class Page>\n<class Task>\nnull\n<class Task>\nnull\ntrue\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}
