package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const identityDecoratorDonor = `module identity_donor;

list<string> seen = ["donor-start"];

export func keep(any target): any { return target; }
export func post(any target, string path): any { return target; }
export func wrapOne(any target): any {
    return func(): string { return "w:" + target(); };
}

func note(any target, string label): any {
    seen.push(label);
    return target;
}

@note("Svc")
export class Svc {
    @note("Svc.ctor")
    func Svc() {}
    @note("Svc.run")
    func run(): string { return "run"; }
}

init {
    seen.push("donor-end");
}

export func seenOrder(): list<string> { return seen; }
`

func writeIdentityDonor(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "identity_donor.gb"), []byte(identityDecoratorDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestParityDecoratorsReturningTargetUnchanged(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;

func keep(any target): any { return target; }
func post(any target, string path): any { return target; }
func wrapOne(any target): any {
    return func(): string { return "w:" + target(); };
}

@post("/y")
func handler(): string { return "h"; }

@keep
func over(int a): int { return a; }
@keep
func over(string a): string { return a + "!"; }

@keep
@wrapOne
func stacked(): string { return "s"; }

@keep
class Box {
    @keep
    func Box() {}
    @post("/m")
    func two(int x): int { return x * 2; }
    @keep
    static func make(): string { return "made"; }
}

class Sub extends Box {
    @keep
    func two(int x): int { return x * 3; }
}

func outer(): string {
    @keep
    func inner(): string { return "in"; }
    return inner();
}

io.println("${handler()} ${over(2)} ${over("s")} ${stacked()}");
io.println("${Box().two(4)} ${Box.make()} ${Sub().two(4)} ${outer()}");
io.println(reflect.decorators(handler)[0]["args"][0]);
`)
	want := "h 2 s! w:s\n8 made 12 in\n/y\n"
	if ev != want || vm != want {
		t.Fatalf("identity decorators:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityImportedDecoratorsReturningTargetUnchanged(t *testing.T) {
	dir := writeIdentityDonor(t)
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import reflect;
import identity_donor as donor;
from identity_donor import post, keep, wrapOne;
from identity_donor import keep as kept;

@post("/y")
func handler(): string { return "h"; }

@kept
func aliased(): string { return "a"; }

@post("/s")
@wrapOne
func stacked(): string { return "s"; }

@donor.keep
func metadataOnly(): string { return "m"; }

@keep
class Box {
    @keep
    func Box() {}
    @post("/m")
    func two(int x): int { return x * 2; }
    @kept
    static func make(): string { return "made"; }
}

class Sub extends Box {}

class Remote extends donor.Svc {
    @keep
    func run(): string { return "remote"; }
}

io.println("${handler()} ${aliased()} ${stacked()} ${metadataOnly()}");
io.println("${Box().two(4)} ${Box.make()} ${Sub().two(5)}");
io.println("${donor.Svc().run()} ${Remote().run()}");
io.println("${reflect.decorators(handler)[0]["args"][0]} ${reflect.decorators(reflect.staticMethod(Box, "make"))[0]["name"]}");
`)
	want := "h a w:s m\n8 made 10\nrun remote\n/y kept\n"
	if ev != want || vm != want {
		t.Fatalf("imported identity decorators:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityClassDecoratorsRunInSourceOrderWithGlobals(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;

list<string> calls = [];

func note(any target, string label): any {
    calls.push(label);
    return target;
}

func wrapNote(any target, string label): any {
    calls.push(label);
    return func(): string { return "w(" + target() + ")"; };
}

calls.push("before A");

@note("A")
class A {
    @note("A.ctor")
    func A() {}
    @note("A.m1")
    func m1(): string { return "m1"; }
    @wrapNote("A.s")
    static func s(): string { return "s"; }
    @note("A.m2")
    func m2(): string { return "m2"; }
}

calls.push("between");

@note("B")
class B extends A {
    @wrapNote("B.m1")
    func m1(): string { return "b1"; }
}

calls.push("after B");
io.println(calls);
io.println(A().m1() + " " + A.s() + " " + B().m1() + " " + B().m2());
`)
	want := "[\"before A\", \"A.ctor\", \"A.m1\", \"A.s\", \"A.m2\", \"A\", \"between\", \"B.m1\", \"B\", \"after B\"]\nm1 w(s) w(b1) m2\n"
	if ev != want || vm != want {
		t.Fatalf("decorator source order:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityImportedModuleDecoratorsRunInSourceOrder(t *testing.T) {
	dir := writeIdentityDonor(t)
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import identity_donor as donor;

io.println(donor.seenOrder());
io.println(donor.Svc().run());
`)
	want := "[\"donor-start\", \"Svc.ctor\", \"Svc.run\", \"Svc\", \"donor-end\"]\nrun\n"
	if ev != want || vm != want {
		t.Fatalf("imported decorator order:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityDecoratorsBeforeGlobalInitialiserFail(t *testing.T) {
	const prelude = "func note(any target): any { calls.push(\"x\"); return target; }\n"
	cases := []struct {
		body string
		want string
	}{
		{"@note\nclass A {}\nlist<string> calls = [];\n", "uncaught RuntimeError: decorator @note: \"calls\" is not declared\n  at <top level> (line 3)"},
		{"class A {\n    @note\n    func m(): string { return \"m\"; }\n}\nlist<string> calls = [];\n", "uncaught RuntimeError: decorator @note: \"calls\" is not declared\n  at <top level> (line 4)"},
		{"@note\nfunc f(): string { return \"f\"; }\nlist<string> calls = [];\n", "uncaught RuntimeError: decorator @note: \"calls\" is not declared\n  at <top level> (line 3)"},
	}
	for _, tc := range cases {
		ev, vm := uncaughtOnBothBackends(t, prelude+tc.body)
		if ev != tc.want || vm != tc.want {
			t.Fatalf("decorator before initialiser for %q:\nevaluator: %q\nvm: %q\nwant: %q", tc.body, ev, vm, tc.want)
		}
	}
}

func TestParityReflectDecoratorNamesMatchExactCase(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;

@Route("GET")
@tag("x")
func index(): string { return "ok"; }

@tag("int")
func over(int v): string { return "i"; }
@tag("string")
func over(string v): string { return "s"; }

@Service
class Users {
    @Get("/u")
    func list(): string { return "l"; }
    @Get("/s")
    static func make(): string { return "m"; }
}

let method = reflect.method(Users, "list");
let staticMethod = reflect.staticMethod(Users, "make");
io.println("${reflect.hasDecorator(index, "Route")} ${reflect.hasDecorator(index, "route")} ${reflect.hasDecorator(index, "TAG")}");
io.println("${reflect.decorators(index, "Route").length()} ${reflect.decorators(index, "route").length()}");
io.println("${reflect.decorator(index, "tag") != null} ${reflect.decorator(index, "Tag") == null}");
io.println("${reflect.decorators(over, "tag").length()} ${reflect.decorators(over, "Tag").length()} ${reflect.hasDecorator(over, "TAG")} ${reflect.decorator(over, "Tag") == null}");
io.println("${reflect.hasDecorator(Users, "Service")} ${reflect.hasDecorator(Users, "service")} ${reflect.decorators(Users, "service").length()}");
io.println("${reflect.hasDecorator(method, "Get")} ${reflect.hasDecorator(method, "get")} ${reflect.decorator(method, "get") == null}");
io.println("${reflect.hasDecorator(staticMethod, "Get")} ${reflect.decorators(staticMethod, "GET").length()}");
`)
	want := "true false false\n1 0\ntrue true\n2 0 false true\ntrue false 0\ntrue false true\ntrue 0\n"
	if ev != want || vm != want {
		t.Fatalf("reflect exact-case:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
