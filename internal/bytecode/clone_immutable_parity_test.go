package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const cloneImmutableBody = `
func tryWrite(string label, callable write): void {
    try {
        write();
        io.println(label + " writable");
    } catch (ImmutableError e) {
        io.println(label + " immutable");
    }
}

let p = clone.deep(LPoint(1, 2));
io.println(freeze.isFrozen(p));
tryWrite("class own", () => { p.x = 9; });
let s = clone.deep(LPoint3(1, 2, 3));
tryWrite("sub own", () => { s.z = 9; });
tryWrite("sub inherited", () => { s.x = 9; });
let u = clone.deep(LUser("u1", "Ada"));
u.name = "Bob";
io.println(u.name);
tryWrite("set-once", () => { u.id = "u2"; });
let a = clone.deep(LAdmin("a1", "Ann", 3));
a.level = 4;
tryWrite("inherited set-once", () => { a.id = "a2"; });
tryWrite("own set-once", () => { a.badge = "b"; });
let m = clone.deep(LMutable(1));
tryWrite("mutable", () => { m.v = 2; });
let nested = [LPoint(1, 1)].deepCopy();
tryWrite("list deepCopy", () => { nested[0].x = 5; });
let held = {"p": LPoint(1, 1)}.deepCopy();
tryWrite("dict deepCopy", () => { held["p"].x = 5; });
let frozenAfter = freeze.shallow(LMutable(1));
tryWrite("freeze.shallow", () => { clone.deep(frozenAfter).v = 5; });
let st = store.Store();
st.set("u", LUser("s1", "Sam"));
let fromStore = st.get("u");
fromStore.name = "Sue";
tryWrite("store set-once", () => { fromStore.id = "x"; });
st.set("p", LPoint(1, 1));
tryWrite("store class", () => { st.get("p").x = 5; });
let original = LPoint(7, 8);
let copy = clone.deep(original);
io.println(copy.x + copy.y);
io.println(copy instanceof LPoint);
io.println(freeze.isFrozen(clone.deep(freeze.shallow([1, 2]))));
`

const cloneImmutableClasses = `
@immutable
class LPoint {
    int x;
    int y;
    func LPoint(int x, int y) { this.x = x; this.y = y; }
}

class LPoint3 extends LPoint {
    int z;
    func LPoint3(int x, int y, int z) { parent(x, y); this.z = z; }
}

class LUser {
    @immutable string id;
    string name;
    func LUser(string id, string name) { this.id = id; this.name = name; }
}

class LAdmin extends LUser {
    int level;
    @immutable string badge;
    func LAdmin(string id, string name, int level) { parent(id, name); this.level = level; this.badge = "x"; }
}

class LMutable {
    int v;
    func LMutable(int v) { this.v = v; }
}
`

const cloneImmutableWant = "true\nclass own immutable\nsub own immutable\nsub inherited immutable\nBob\nset-once immutable\ninherited set-once immutable\nown set-once immutable\nmutable writable\nlist deepCopy immutable\ndict deepCopy immutable\nfreeze.shallow immutable\nstore set-once immutable\nstore class immutable\n15\ntrue\nfalse\n"

func TestParityCloneDeepKeepsImmutability(t *testing.T) {
	source := "import io;\nimport clone;\nimport freeze;\nimport store;\n" + cloneImmutableClasses + cloneImmutableBody
	ev, vm := parityOutputsStdlib(t, source)
	if ev != cloneImmutableWant || vm != cloneImmutableWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, cloneImmutableWant)
	}
}

const cloneImmutableModule = `module cloneimm.shapes;

@immutable
export class Point {
    int x;
    int y;
    func Point(int x, int y) { this.x = x; this.y = y; }
}

export class User {
    @immutable string id;
    string name;
    func User(string id, string name) { this.id = id; this.name = name; }
}
`

const cloneImmutableCrossModuleClasses = `
import cloneimm.shapes as shapes;

class LPoint extends shapes.Point {
    func LPoint(int x, int y) { parent(x, y); }
}

class LPoint3 extends shapes.Point {
    int z;
    func LPoint3(int x, int y, int z) { parent(x, y); this.z = z; }
}

class LUser extends shapes.User {
    func LUser(string id, string name) { parent(id, name); }
}

class LAdmin extends shapes.User {
    int level;
    @immutable string badge;
    func LAdmin(string id, string name, int level) { parent(id, name); this.level = level; this.badge = "x"; }
}

class LMutable {
    int v;
    func LMutable(int v) { this.v = v; }
}
`

func TestParityCloneDeepKeepsImmutabilityAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cloneimm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cloneimm", "shapes.gb"), []byte(cloneImmutableModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import io;\nimport clone;\nimport freeze;\nimport store;\n" + cloneImmutableCrossModuleClasses + cloneImmutableBody + `
let direct = clone.deep(shapes.Point(1, 2));
tryWrite("module class", () => { direct.x = 3; });
let du = clone.deep(shapes.User("d", "Dan"));
du.name = "Dee";
tryWrite("module set-once", () => { du.id = "e"; });
`
	want := cloneImmutableWant + "module class immutable\nmodule set-once immutable\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
