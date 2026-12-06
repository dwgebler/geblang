package bytecode_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const cloneHookBody = `
func log(string s): void { io.println(s); }

let n = Node("root");
n.kids.push(Node("a"));
n.kids.push(Leaf("b"));
n.kids.push(n.kids[0]);
n.kids[0].kids.push(n);
let c = clone.deep(n);
log("copies ${c.copies} ${c.kids[0].copies} ${c.kids[1].copies}");
log("alias ${c.kids[0] is c.kids[2]} cycle ${c.kids[0].kids[0] is c}");
log("independent ${c.kids is n.kids} ${n.copies}");

let t = [Tagged("t1"), {"k": Tagged("t2")}].deepCopy();
log("tagged ${t[0].tag} ${t[1]["k"].tag}");

let o = Order("root");
o.b = Order("b");
o.a = Order("a");
o.a.a = Order("a.a");
o.b.a = o.a;
clone.deep(o);

let f = clone.deep(Frozen(2, "x"));
log("frozen ${f.v} ${f.id}");
try { f.v = 1; } catch (ImmutableError e) { log("frozen relocked"); }
let s = clone.deep(Account("id1", "Ada"));
log("set-once ${s.id} ${s.owner}");
try { s.id = "z"; } catch (ImmutableError e) { log("set-once relocked"); }

let bx = clone.deep(Box<int>(4));
log("generic ${bx.v} ${bx instanceof Box<int>}");

let nest = clone.deep(Nester(Tagged("inner")));
log("nested ${nest.extra.tag} ${nest.held.tag}");

try {
    clone.deep([Tagged("before"), Refuser(), Tagged("after")]);
} catch (ValueError e) {
    log("refused ${e.message}");
}

func takesConst(const Tagged x): string { return x.tag; }
log("const ${takesConst(Tagged("c"))}");
let st = store.Store();
st.set("t", Tagged("s"));
log("store ${st.get("t").tag}");
`

const cloneHookClasses = `
class Node {
    string name;
    list<Node> kids = [];
    int copies = 0;
    func Node(string name) { this.name = name; }
    func __clone(Node original): void {
        this.copies = original.copies + 1;
        log("hook ${this.name} kidsCopied=${!(this.kids is original.kids)} same=${this is original}");
    }
}

class Leaf extends Node {
    func Leaf(string name) { parent(name); }
    func __clone(Leaf original): void {
        parent.__clone(original);
        log("leaf ${this.name}");
    }
}

interface Stamp {
    func __clone(): void {
        log("stamp default");
    }
}

class Tagged implements Stamp {
    string tag;
    func Tagged(string tag) { this.tag = tag; }
}

class Order {
    string name;
    ?Order a = null;
    ?Order b = null;
    func Order(string name) { this.name = name; }
    func __clone(): void { log("order ${this.name}"); }
}

@immutable
class Frozen {
    int v;
    string id;
    func Frozen(int v, string id) { this.v = v; this.id = id; }
    func __clone(): void { this.v = this.v * 10; this.id = this.id + "!"; }
}

class Account {
    @immutable string id;
    string owner;
    func Account(string id, string owner) { this.id = id; this.owner = owner; }
    func __clone(): void { this.id = this.id + "-copy"; }
}

class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func __clone(Box<T> original): void { log("box hook ${original.v}"); }
}

class Nester {
    Tagged held;
    ?Tagged extra = null;
    func Nester(Tagged held) { this.held = held; }
    func __clone(): void { this.extra = clone.deep(this.held); }
}

class Refuser {
    func Refuser() {}
    func __clone(): void { throw ValueError("no copies"); }
}
`

const cloneHookWant = "hook a kidsCopied=true same=false\n" +
	"hook b kidsCopied=true same=false\nleaf b\n" +
	"hook root kidsCopied=true same=false\n" +
	"copies 1 1 1\nalias true cycle true\nindependent false 0\n" +
	"stamp default\nstamp default\ntagged t1 t2\n" +
	"order a.a\norder a\norder b\norder root\n" +
	"frozen 20 x!\nfrozen relocked\n" +
	"set-once id1-copy Ada\nset-once relocked\n" +
	"box hook 4\ngeneric 4 true\n" +
	"stamp default\nstamp default\nnested inner inner\n" +
	"stamp default\nrefused no copies\n" +
	"const c\nstore s\n"

func TestParityCloneHook(t *testing.T) {
	source := "import io;\nimport clone;\nimport store;\n" + cloneHookClasses + cloneHookBody
	ev, vm := parityOutputsStdlib(t, source)
	if ev != cloneHookWant || vm != cloneHookWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, cloneHookWant)
	}
}

const cloneHookModule = `module clonehook.base;
import io;

export interface Stamp {
    func __clone(): void {
        io.println("stamp default");
    }
}

export class Node {
    string name;
    list<Node> kids = [];
    int copies = 0;
    func Node(string name) { this.name = name; }
    func __clone(Node original): void {
        this.copies = original.copies + 1;
        io.println("hook ${this.name} kidsCopied=${!(this.kids is original.kids)} same=${this is original}");
    }
}

export class Res {
    string n;
    func Res(string n) { this.n = n; }
    func ~Res() { io.println("destroy ${this.n}"); }
}
`

func TestParityCloneHookAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "clonehook"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "clonehook", "base.gb"), []byte(cloneHookModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import clone;
import clonehook.base as base;

func log(string s): void { io.println(s); }

class Leaf extends base.Node {
    func Leaf(string name) { parent(name); }
    func __clone(Leaf original): void {
        parent.__clone(original);
        log("leaf ${this.name}");
    }
}
class Plain extends base.Node {
    func Plain(string name) { parent(name); }
}
class Tagged implements base.Stamp {
    string tag;
    func Tagged(string tag) { this.tag = tag; }
}

let n = base.Node("root");
n.kids.push(Leaf("b"));
n.kids.push(Plain("p"));
let c = clone.deep(n);
log("copies ${c.copies} ${c.kids[0].copies} ${c.kids[1].copies}");
let t = [Tagged("t")].deepCopy();
log("tag ${t[0].tag}");
`
	want := "hook b kidsCopied=true same=false\nleaf b\n" +
		"hook p kidsCopied=true same=false\n" +
		"hook root kidsCopied=true same=false\n" +
		"copies 1 1 1\nstamp default\ntag t\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityDeepCopiesAreDestroyed(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "clonehook"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "clonehook", "base.gb"), []byte(cloneHookModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import clone;
import clonehook.base as base;

class Local {
    string n;
    func Local(string n) { this.n = n; }
    func __clone(): void { this.n = this.n + "-copy"; }
    func ~Local() { io.println("destroy ${this.n}"); }
}

class Refused {
    func Refused() {}
    func __clone(): void { throw ValueError("no"); }
    func ~Refused() { io.println("destroy refused"); }
}

let a = Local("a");
let b = clone.deep(a);
let r = clone.deep(base.Res("r"));
let xs = [Local("x")].deepCopy();
let gone = clone.deep(Local("gone"));
del gone;
try {
    clone.deep(Refused());
} catch (ValueError e) {
    io.println("refused");
}
io.println("end");
`
	want := "destroy gone-copy\nrefused\nend\n" +
		"destroy refused\n" +
		"destroy gone\ndestroy x-copy\ndestroy x\ndestroy r\ndestroy r\ndestroy a-copy\ndestroy a\n"
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	ev := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir})
	if _, err := ev.Eval(program); err != nil {
		t.Fatalf("evaluator error: %v", err)
	}
	if err := ev.Cleanup(); err != nil {
		t.Fatalf("evaluator cleanup: %v", err)
	}
	chunk, err := bytecode.Compile(program, []byte(source), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	var vmOut bytes.Buffer
	stateful := evaluator.NewWithArgsAndModulePaths(&vmOut, nil, []string{dir})
	loader := newHarnessLoader(&vmOut, stateful)
	loader.SetModulePaths([]string{dir})
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, &vmOut, loader)
	loader.SetMainVM(vm)
	vm.SetModulePaths([]string{dir})
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	if err := vm.Run(); err != nil {
		t.Fatalf("vm error: %v", err)
	}
	if err := vm.Cleanup(); err != nil {
		t.Fatalf("vm cleanup: %v", err)
	}
	if evOut.String() != want || vmOut.String() != want {
		t.Fatalf("evaluator %q, vm %q, want %q", evOut.String(), vmOut.String(), want)
	}
}
