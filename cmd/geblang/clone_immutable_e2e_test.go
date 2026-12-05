package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCloneDeepKeepsImmutability_AcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: cloneimm\nversion: 0.0.1\n",
		"shapes.gb": `module shapes;
@immutable
export class Point {
    int x;
    func Point(int x) { this.x = x; }
}
export class Account {
    @immutable string id;
    string owner;
    func Account(string id, string owner) { this.id = id; this.owner = owner; }
}
`,
		"app.gb": `module app;
import io;
import clone;
import shapes;
class Point2 extends shapes.Point {
    int y;
    func Point2(int x, int y) { parent(x); this.y = y; }
}
@immutable
class Local {
    int v;
    func Local(int v) { this.v = v; }
}
func attempt(string label, callable write): void {
    try {
        write();
        io.println(label + " writable");
    } catch (ImmutableError e) {
        io.println(label + " immutable");
    }
}
export func main(list<string> args): int {
    let p = clone.deep(shapes.Point(1));
    attempt("module class", () => { p.x = 2; });
    let q = clone.deep(Point2(1, 2));
    attempt("subclass own", () => { q.y = 3; });
    attempt("subclass inherited", () => { q.x = 3; });
    let a = clone.deep(shapes.Account("a", "Ada"));
    a.owner = "Bob";
    io.println(a.owner);
    attempt("set-once", () => { a.id = "b"; });
    let l = [Local(1)].deepCopy();
    attempt("local nested", () => { l[0].v = 2; });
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
	out := filepath.Join(dir, "cloneimm")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	results := map[string]string{
		"cold VM":      run(bin, "-m", "app"),
		"cached VM":    run(bin, "-m", "app"),
		"evaluator":    run(bin, "--disable-vm", "-m", "app"),
		"built binary": run(out),
	}
	want := "module class immutable\nsubclass own immutable\nsubclass inherited immutable\nBob\nset-once immutable\nlocal nested immutable\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}
