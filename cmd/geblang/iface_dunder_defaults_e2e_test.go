package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

const ifaceDunderContract = `module contract;
export interface Hooked {
    func __serialize(): any { return {"via": "default"}; }
    func __string(): string { return "hooked"; }
    func __lt(any other): bool { return true; }
    func __add(any other): any { return "add"; }
    func __neg(): any { return "neg"; }
    func __index(any k): any { return "idx"; }
    func __setIndex(any k, any v): void { this.log.push("setIndex"); }
    func __contains(any k): bool { return true; }
    func __invoke(any x): any { return "invoked"; }
    func __get(string name): any { return "get"; }
    func __set(string name, any value): void { this.log.push("set"); }
    func __call(string name, list<any> args): any { return "call"; }
    func __enter(): any { this.log.push("enter"); return this; }
    func __exit(): void { this.log.push("exit"); }
    func __int(): int { return 42; }
}
export interface Iter {
    func __iter(): any { return [1, 2]; }
}
export interface Stamped {
    func __clone(): void { this.tag = "cloned"; }
}
`

const ifaceDunderImpl = `module impl;
import json;
import contract;
export class Impl implements contract.Hooked {
    list<string> log = [];
    func Impl() {}
}
export class ImplIter implements contract.Iter {
    func ImplIter() {}
}
export class ImplStamped implements contract.Stamped {
    string tag = "orig";
    func ImplStamped() {}
}
export func encode(any value): string { return json.stringify(value); }
`

const ifaceDunderApp = `module app;
import io;
import json;
import clone;
import contract;
import impl;
class Local implements contract.Hooked {
    list<string> log = [];
    func Local() {}
}
class SubImpl extends impl.Impl {
    func SubImpl() { parent(); }
}
class LocalIter implements contract.Iter {
    func LocalIter() {}
}
class LocalStamped implements contract.Stamped {
    string tag = "orig";
    func LocalStamped() {}
}
export func main(list<string> args): int {
for (t in [Local(), impl.Impl(), SubImpl()]) {
    any idx = t["k"];
    bool has = "k" in t;
    any called = t.nothing(1);
    io.println("${t} ${t < 1} ${t + 1} ${-t} ${idx} ${has} ${t.missing} ${called} ${t(3)} ${t instanceof callable} ${t as int}");
    io.println("${json.stringify(t)} ${impl.encode(t)}");
    t.missing = 1;
    t["k"] = 2;
    with (t) {
        t.log.push("body");
    }
    io.println(t.log);
}
for (s in [LocalIter(), impl.ImplIter()]) {
    for (x in s) {
        io.println(x);
    }
}
for (s in [LocalStamped(), impl.ImplStamped()]) {
    any c = clone.deep(s);
    io.println("${c.tag} ${s.tag}");
}
return 0;
}
`

const ifaceDunderWant = `hooked true add neg idx true get call invoked true 42
{"via":"default"} {"via":"default"}
["set", "setIndex", "enter", "body", "exit"]
hooked true add neg idx true get call invoked true 42
{"via":"default"} {"via":"default"}
["set", "setIndex", "enter", "body", "exit"]
hooked true add neg idx true get call invoked true 42
{"via":"default"} {"via":"default"}
["set", "setIndex", "enter", "body", "exit"]
1
2
1
2
cloned orig
cloned orig
`

type projectLane struct{ name, got string }

// projectLanes runs module app of a project cold, cached, on the evaluator and as a built binary.
func projectLanes(t *testing.T, files map[string]string) []projectLane {
	t.Helper()
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	project := map[string]string{"geblang.yaml": "name: lanes\nversion: 0.0.1\n"}
	for name, source := range files {
		project[name] = source
	}
	writeFixtureFiles(t, dir, project)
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
	out := filepath.Join(dir, "lanes")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	return []projectLane{
		{"cold VM", run(bin, "-m", "app")},
		{"cached VM", run(bin, "-m", "app")},
		{"evaluator", run(bin, "--disable-vm", "-m", "app")},
		{"built binary", run(out)},
	}
}

func TestCrossModuleInterfaceDefaultDunders_AcrossCachedAndBuiltPaths(t *testing.T) {
	lanes := projectLanes(t, map[string]string{
		"contract.gb": ifaceDunderContract,
		"impl.gb":     ifaceDunderImpl,
		"app.gb":      ifaceDunderApp,
	})
	for _, lane := range lanes {
		if lane.got != ifaceDunderWant {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, ifaceDunderWant)
		}
	}
}
