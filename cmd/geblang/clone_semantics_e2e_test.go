package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

type cloneLane struct{ name, got string }

// runCloneLanes runs module app from a two-module project cold, cached, on the evaluator and as a built binary.
func runCloneLanes(t *testing.T, donor, app string) []cloneLane {
	t.Helper()
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: clonesem\nversion: 0.0.1\n",
		"donor.gb":     donor,
		"app.gb":       app,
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
	out := filepath.Join(dir, "clonesem")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	return []cloneLane{
		{"cold VM", run(bin, "-m", "app")},
		{"cached VM", run(bin, "-m", "app")},
		{"evaluator", run(bin, "--disable-vm", "-m", "app")},
		{"built binary", run(out)},
	}
}

func TestCloneDeepErrorState_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
export class DonorErr extends RuntimeError {
    int code;
    func DonorErr(string m, int code) { parent(m); this.code = code; }
}
`
	app := `module app;
import io;
import clone;
import donor;
class LocalErr extends donor.DonorErr {
    string detail;
    func LocalErr(string m) { parent(m, 2); this.detail = "d"; }
}
func show(any e): void {
    try {
        throw e;
    } catch (donor.DonorErr c) {
        io.println("${c.message} ${c.code} ${c instanceof RuntimeError}");
    }
}
export func main(list<string> args): int {
    show(clone.deep(donor.DonorErr("module", 1)));
    show(clone.deep(LocalErr("local")));
    show([LocalErr("listed")].deepCopy()[0]);
    return 0;
}
`
	want := "module 1 true\nlocal 2 true\nlisted 2 true\n"
	for _, lane := range runCloneLanes(t, donor, app) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}

func TestConstParamErrorState_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
export class DonorErr extends RuntimeError {
    int code;
    func DonorErr(string m, int code) { parent(m); this.code = code; }
}
export func rethrow(const DonorErr e): void { throw e; }
`
	app := `module app;
import io;
import donor;
class LocalErr extends donor.DonorErr {
    func LocalErr(string m) { parent(m, 2); }
}
func local(const LocalErr e): void { throw e; }
export func main(list<string> args): int {
    try { donor.rethrow(LocalErr("across")); } catch (LocalErr e) { io.println("${e.message} ${e.code}"); }
    try { local(LocalErr("local")); } catch (donor.DonorErr e) { io.println("${e.message} ${e.code}"); }
    return 0;
}
`
	want := "across 2\nlocal 2\n"
	for _, lane := range runCloneLanes(t, donor, app) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}

func TestCloneDeepRebindsMethodValues_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
export class Counter {
    int v = 0;
    func Counter() {}
    func inc(): void { this.v = this.v + 1; }
}
`
	app := `module app;
import io;
import clone;
import donor;
class Sub extends donor.Counter {
    func Sub() { parent(); }
    func twice(): void { this.inc(); this.inc(); }
}
func call(any f): void { f(); }
export func main(list<string> args): int {
    let c = donor.Counter();
    let a = clone.deep([c, c.inc]);
    call(a[1]);
    let s = Sub();
    let b = [s, s.twice, s.inc].deepCopy();
    call(b[1]);
    call(b[2]);
    io.println("${c.v} ${a[0].v} ${s.v} ${b[0].v}");
    return 0;
}
`
	want := "0 1 0 3\n"
	for _, lane := range runCloneLanes(t, donor, app) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}

func TestCloneDeepCopiesEnumPayloads_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
export enum Shape {
    Circle(list<int>),
    Empty
}
`
	app := `module app;
import io;
import clone;
import donor;
func radii(donor.Shape s): list<int> {
    return match (s) {
        case donor.Shape.Circle(list<int> r) => r;
        default => [];
    };
}
export func main(list<string> args): int {
    let r = [1];
    let s = clone.deep(donor.Shape.Circle(r));
    radii(s).push(2);
    let l = [donor.Shape.Circle(r)].deepCopy();
    radii(l[0]).push(3);
    io.println("${r} ${s} ${l[0]}");
    return 0;
}
`
	want := "[1] Shape.Circle([1, 2]) Shape.Circle([1, 3])\n"
	for _, lane := range runCloneLanes(t, donor, app) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}

func TestCloneHookAndCopyDestructors_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
import io;
export interface Stamped {
    func __clone(): void { io.println("stamp ${this.name}"); }
}
export class Node implements Stamped {
    string name;
    list<Node> kids = [];
    func Node(string name) { this.name = name; }
}
export class Res {
    string n;
    func Res(string n) { this.n = n; }
    func __clone(Res original): void { this.n = original.n + "-copy"; }
    func ~Res() { io.println("destroy ${this.n}"); }
}
`
	app := `module app;
import io;
import clone;
import donor;
@immutable
class Leaf extends donor.Node {
    int v;
    func Leaf(string name) { parent(name); this.v = 1; }
    func __clone(Leaf original): void {
        parent.__clone();
        this.v = original.v + 1;
    }
}
class Refuser {
    func Refuser() {}
    func __clone(): void { throw ValueError("refused"); }
}
export func main(list<string> args): int {
    let root = donor.Node("root");
    root.kids.push(Leaf("leaf"));
    root.kids.push(donor.Node("b"));
    let c = clone.deep(root);
    io.println(c.kids[0].v);
    let r = [donor.Res("r")].deepCopy();
    try { clone.deep(Refuser()); } catch (ValueError e) { io.println(e.message); }
    io.println("end");
    return 0;
}
`
	want := "stamp leaf\nstamp b\nstamp root\n2\nrefused\nend\ndestroy r-copy\ndestroy r\n"
	for _, lane := range runCloneLanes(t, donor, app) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
