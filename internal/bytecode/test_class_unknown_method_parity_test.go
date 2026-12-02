package bytecode_test

import "testing"

const testClassUnknownMethodProbe = `
func probe(func f): void {
    try {
        f();
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}
`

func TestTestClassUnknownMethodParity(t *testing.T) {
	source := `
import io;
import test;
` + testClassUnknownMethodProbe + `
class T extends test.Test {
    func run(): void {
        probe(func(): void { this.nope(1); });
        probe(func(): void { this.nope(x: 1); });
        probe(func(): void { let f = this.nope; f(1); });
        any cls = T;
        probe(func(): void { cls.nope(1); });
    }
}
T().run();
`
	want := "unknown method T.nope\nunknown method T.nope\nT has no field nope\nunknown static method T.nope\n"
	ev, vm := parityOutputsStdlib(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestTestClassUnknownMethodImportedBaseParity(t *testing.T) {
	modules := map[string]string{
		"suitebase.gb": `module suitebase;
import test;
export class Base extends test.Test {
    func helper(): int { return 1; }
}
`,
	}
	source := `
import io;
import suitebase;
` + testClassUnknownMethodProbe + `
class Mid extends suitebase.Base {
}
class Leaf extends Mid {
    func run(): void {
        io.println(this.helper());
        probe(func(): void { this.nope(1); });
        probe(func(): void { this.nope(x: 1); });
    }
}
Leaf().run();
`
	want := "1\nunknown method Leaf.nope\nunknown method Leaf.nope\n"
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
