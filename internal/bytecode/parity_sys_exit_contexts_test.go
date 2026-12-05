package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sysExitContextsDonor = `module sys_exit_contexts_donor;
import sys;

export class Quits {
    func Quits(int code) {
        sys.exit(code);
    }
}

export class QuitsBase {
    func QuitsBase() {
        sys.exit(41);
    }
}

export class QuitsOnString {
    func __string(): string {
        sys.exit(42);
        return "never";
    }
}

export func mapExits(list<int> xs, int code): list<int> {
    return xs.map(func(int x): int { sys.exit(code); return x; });
}
`

const sysExitContextsSource = `import sys;
import io;
import test;
import sys_exit_contexts_donor as donor;

let gate = false;
let reached = 0;

func bail(int code): int {
    if (gate) {
        sys.exit(code);
    }
    return 0;
}

class OwnCtor {
    func OwnCtor() { bail(1); }
}

class Parent {
    func Parent() { bail(2); }
}

class ExplicitChild extends Parent {
    func ExplicitChild() { parent(); }
}

class ImplicitChild extends Parent {
    func ImplicitChild() { reached = reached + 0; }
}

class InheritedChild extends Parent {
}

class FieldInit {
    int v = bail(3);
}

class Hooks {
    func __string(): string { bail(4); return "h"; }
    func __add(Hooks other): Hooks { bail(5); return this; }
    func __eq(any other): bool { bail(6); return true; }
    func __get(string name): any { bail(7); return 1; }
    func __set(string name, any value): void { bail(8); }
    func __index(int i): int { bail(9); return i; }
    func __contains(any value): bool { bail(10); return true; }
}

class Steps {
    func __next(): any { bail(11); return 1; }
    func __done(): bool { return false; }
}

class Iterable {
    func __iter(): Steps { return Steps(); }
}

class Resource {
    func __enter(): Resource { bail(12); return this; }
    func __exit(): void { }
}

class ExitingResource {
    func __exit(): void { bail(13); }
}

class Doomed {
    func ~Doomed() { bail(14); }
}

func wrapping(callable fn): callable {
    return func(): void { bail(15); };
}

@wrapping
func wrapped(): void { }

func deferring(): void {
    defer bail(16);
}

func generating(): generator<int> {
    bail(17);
    yield 1;
}

func defaulted(int x = bail(18)): int {
    return x;
}

class InCrossModuleBase extends donor.QuitsBase {
    func InCrossModuleBase() { parent(); }
}

class ExitSubject extends test.Test {
    @test
    func ownConstructor(): void { if (gate) { OwnCtor(); reached = reached + 1; } }

    @test
    func explicitParent(): void { if (gate) { ExplicitChild(); reached = reached + 1; } }

    @test
    func implicitParent(): void { if (gate) { ImplicitChild(); reached = reached + 1; } }

    @test
    func inheritedConstructor(): void { if (gate) { InheritedChild(); reached = reached + 1; } }

    @test
    func fieldInitialiser(): void { if (gate) { FieldInit(); reached = reached + 1; } }

    @test
    func stringHook(): void { if (gate) { string s = "${Hooks()}"; reached = reached + 1; } }

    @test
    func operatorHook(): void { if (gate) { Hooks h = Hooks() + Hooks(); reached = reached + 1; } }

    @test
    func equalityHook(): void { if (gate) { bool b = Hooks() == Hooks(); reached = reached + 1; } }

    @test
    func getHook(): void { if (gate) { any v = Hooks().missing; reached = reached + 1; } }

    @test
    func setHook(): void { if (gate) { Hooks h = Hooks(); h.missing = 1; reached = reached + 1; } }

    @test
    func indexHook(): void { if (gate) { int v = Hooks()[0]; reached = reached + 1; } }

    @test
    func containsHook(): void { if (gate) { bool b = 1 in Hooks(); reached = reached + 1; } }

    @test
    func iteratorHook(): void { if (gate) { for (x in Iterable()) { reached = reached + 1; } } }

    @test
    func withEnter(): void { if (gate) { with (r = Resource()) { reached = reached + 1; } } }

    @test
    func withExit(): void { if (gate) { with (r = ExitingResource()) { } reached = reached + 1; } }

    @test
    func destructor(): void { if (gate) { Doomed d = Doomed(); del d; reached = reached + 1; } }

    @test
    func decoratorWrapper(): void { if (gate) { wrapped(); reached = reached + 1; } }

    @test
    func deferredCall(): void { if (gate) { deferring(); reached = reached + 1; } }

    @test
    func generatorBody(): void { if (gate) { for (x in generating()) { reached = reached + 1; } } }

    @test
    func defaultArgument(): void { if (gate) { defaulted(); reached = reached + 1; } }

    @test
    func matchArm(): void {
        if (gate) {
            int v = match (1) {
                case 1 => bail(19);
                default => 0;
            };
            reached = reached + 1;
        }
    }

    @test
    func finallyBlock(): void {
        if (gate) {
            try { reached = reached + 0; } finally { bail(20); }
            reached = reached + 1;
        }
    }

    @test
    func catchBlockAroundExit(): void {
        if (gate) {
            try { bail(21); } catch (Error e) { reached = reached + 1; }
            reached = reached + 1;
        }
    }

    @test
    func crossModuleConstructor(): void { if (gate) { donor.Quits(40); reached = reached + 1; } }

    @test
    func crossModuleParent(): void { if (gate) { InCrossModuleBase(); reached = reached + 1; } }

    @test
    func crossModuleHook(): void { if (gate) { string s = "${donor.QuitsOnString()}"; reached = reached + 1; } }

    @test
    func crossModuleNativeCallback(): void { if (gate) { donor.mapExits([1], 43); reached = reached + 1; } }
}

gate = true;
let r = test.run(ExitSubject);
gate = false;
io.println("${reached} ${r["total"]} ${r["failed"]}");
for (f in r["failures"]) { io.println(f); }
`

func TestParitySysExitPropagatesFromEveryContext(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sys_exit_contexts_donor.gb"), []byte(sysExitContextsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, sysExitContextsSource)
	want := "0 27 27\n" + strings.Join([]string{
		"ownConstructor: called sys.exit(1)",
		"explicitParent: called sys.exit(2)",
		"implicitParent: called sys.exit(2)",
		"inheritedConstructor: called sys.exit(2)",
		"fieldInitialiser: called sys.exit(3)",
		"stringHook: called sys.exit(4)",
		"operatorHook: called sys.exit(5)",
		"equalityHook: called sys.exit(6)",
		"getHook: called sys.exit(7)",
		"setHook: called sys.exit(8)",
		"indexHook: called sys.exit(9)",
		"containsHook: called sys.exit(10)",
		"iteratorHook: called sys.exit(11)",
		"withEnter: called sys.exit(12)",
		"withExit: called sys.exit(13)",
		"destructor: called sys.exit(14)",
		"decoratorWrapper: called sys.exit(15)",
		"deferredCall: called sys.exit(16)",
		"generatorBody: called sys.exit(17)",
		"defaultArgument: called sys.exit(18)",
		"matchArm: called sys.exit(19)",
		"finallyBlock: called sys.exit(20)",
		"catchBlockAroundExit: called sys.exit(21)",
		"crossModuleConstructor: called sys.exit(40)",
		"crossModuleParent: called sys.exit(41)",
		"crossModuleHook: called sys.exit(42)",
		"crossModuleNativeCallback: called sys.exit(43)",
	}, "\n") + "\n"
	if ev != want || vm != want {
		t.Fatalf("want:\n%s\nevaluator:\n%s\nvm:\n%s", want, ev, vm)
	}
}
