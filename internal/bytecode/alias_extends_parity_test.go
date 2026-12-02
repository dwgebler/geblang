package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const aliasExtendsBaseModule = `module aliasext.base;

export class Base {
    string name = "b";
    func Base(string n) { this.name = n; }
    func hello(): string { return "hi " + this.name; }
}

export interface Greeter {
    func greet(): string;
    func wave(): string { return "wave"; }
}

export class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func get(): T { return this.v; }
    func put(T x) { this.v = x; }
}
`

const aliasExtendsFacadeModule = `module aliasext.facade;
import aliasext.base as basemod;

export type Base = basemod.Base;
export type Base2 = Base;
export type G = basemod.Greeter;
export type IntBox = basemod.Box<int>;

export class Mid extends Base {
    func Mid() { parent("mid"); }
}

export class Mid2 extends Base2 implements G {
    func Mid2() { parent("mid2"); }
    func greet(): string { return "g " + this.name; }
}

export class IntCell extends IntBox {
    func IntCell(int v) { parent(v); }
}
`

const aliasExtendsRelayModule = `module aliasext.relay;
import aliasext.facade as facade;

export type Base3 = facade.Base;
`

const aliasExtendsSource = `import io;
import reflect;
import aliasext.base as basemod;
import aliasext.facade as facade;
import aliasext.relay as relay;
from aliasext.facade import Base as FB;

type LB = facade.Base;

class Local extends facade.Base {
    func Local() { parent("local"); }
}
class ViaFrom extends FB {
    func ViaFrom() { parent("from"); }
}
class ViaRelay extends relay.Base3 {
    func ViaRelay() { parent("relay"); }
}
class IntLocal extends facade.IntBox {
    func IntLocal(int v) { parent(v); }
}
class ViaLocalAlias extends LB implements facade.G {
    func ViaLocalAlias() { parent("la"); }
    func greet(): string { return "g " + this.name; }
}
class Grand extends facade.Mid {}

io.println(facade.Mid().hello());
io.println(facade.Mid2().greet() + " " + facade.Mid2().wave());
io.println(Local().hello());
io.println(ViaFrom().hello());
io.println(ViaRelay().hello());
io.println(IntLocal(4).get());
io.println(ViaLocalAlias().greet() + " " + ViaLocalAlias().wave());
io.println(Grand().hello());
io.println(Local() instanceof basemod.Base);
io.println(ViaRelay() instanceof facade.Base);
io.println(ViaLocalAlias() instanceof basemod.Greeter);
io.println(reflect.parent(IntLocal));
io.println(reflect.parent(facade.Mid2));
io.println(reflect.interfaces(ViaLocalAlias));
io.println(facade.IntCell(2).get());
try {
    IntLocal(1).put("s");
    io.println("put accepted");
} catch (TypeError e) {
    io.println("put rejected");
}
try {
    facade.IntCell(1).put("s");
    io.println("cell put accepted");
} catch (TypeError e) {
    io.println("cell put rejected");
}
`

func TestParityExtendsThroughCrossModuleTypeAlias(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "aliasext"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"base.gb":   aliasExtendsBaseModule,
		"facade.gb": aliasExtendsFacadeModule,
		"relay.gb":  aliasExtendsRelayModule,
	} {
		if err := os.WriteFile(filepath.Join(dir, "aliasext", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, aliasExtendsSource)
	want := "hi mid\ng mid2 wave\nhi local\nhi from\nhi relay\n4\ng la wave\nhi mid\ntrue\ntrue\ntrue\nBox\nBase\n[\"Greeter\"]\n2\nput rejected\ncell put rejected\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

const aliasExtendsLocalSource = `import io;
import reflect;

class Base {
    string name = "b";
    func Base(string n) { this.name = n; }
    func hello(): string { return "hi " + this.name; }
}

class Late extends LateAlias {
    func Late() { parent("late"); }
}
type LateAlias = Base;
interface Named {
    func label(): string;
    func shout(): string { return this.label() + "!"; }
}
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func put(T x) { this.v = x; }
}

type B = Base;
type BB = B;
type N = Named;
type IntBox = Box<int>;

interface Titled extends N {
    func title(): string { return "Dr " + this.label(); }
}
type TT = Titled;

class C extends BB implements N {
    func C(string n) { parent(n + "!"); }
    func label(): string { return this.name; }
}
class P implements TT {
    func label(): string { return "p"; }
}
class E extends IntBox {
    func E(int v) { parent(v); }
}
enum Color implements N {
    Red;
    func label(): string { return "red"; }
}

io.println(C("x").hello() + " " + C("y").shout());
io.println(Late().hello());
io.println(P().title());
io.println(Color.Red.shout());
io.println(C("z") instanceof Base);
io.println(C("z") instanceof B);
io.println(P() instanceof N);
io.println(reflect.parent(C));
io.println(reflect.parent(Late));
io.println(reflect.interfaces(C));
try {
    E(1).put("s");
    io.println("put accepted");
} catch (TypeError e) {
    io.println("put rejected");
}
`

func TestParityExtendsThroughLocalTypeAlias(t *testing.T) {
	ev, vm := parityOutputs(t, aliasExtendsLocalSource)
	want := "hi x! y!!\nhi late\nDr p\nred!\ntrue\ntrue\ntrue\nBase\nBase\n[\"Named\"]\nput rejected\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

const crossParentDefaultClassModule = `module aliasext.kid;
import aliasext.base as basemod;

export class Kid extends basemod.Base implements basemod.Greeter {
    func Kid() { parent("kid"); }
    func greet(): string { return "g " + this.name; }
}
`

func TestParityImportedClassWithCrossModuleParentUsesInterfaceDefault(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "aliasext"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"base.gb": aliasExtendsBaseModule, "kid.gb": crossParentDefaultClassModule} {
		if err := os.WriteFile(filepath.Join(dir, "aliasext", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, "import io;\nimport aliasext.kid as kid;\nio.println(kid.Kid().hello() + \" \" + kid.Kid().wave());\n")
	want := "hi kid wave\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
