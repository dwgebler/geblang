package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const decoratedOverloadWrapperProgram = `
func probe(string label, callable f): void {
    try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${e.class}: ${e.message}"); }
}
probe("int", func(): any { return Svc().over(3); });
probe("str", func(): any { return Svc().over("z"); });
probe("sub", func(): any { return SubSvc().over("z"); });
probe("value", func(): any { let m = Svc().over; return m("z"); });
probe("reflect", func(): any { let m = reflect.method(SubSvc(), "over"); return m("z"); });
probe("static", func(): any { return Svc.make("z"); });
probe("staticValue", func(): any { let m = Svc.make; return m("z"); });
probe("top", func(): any { return top("z"); });
probe("topValue", func(): any { let f = top; return f("z"); });
`

const decoratedOverloadWrapperDecls = `func doubler(any next): any { return func(int x): int { return next(x) * 2; }; }
class Svc {
    @doubler func over(int x): int { return x; }
    @doubler func over(string s): int { return 7; }
    @doubler static func make(int x): int { return x; }
    @doubler static func make(string s): int { return 7; }
}
class SubSvc extends Svc {}
@doubler func top(int x): int { return x; }
@doubler func top(string s): int { return 7; }
`

const decoratedOverloadWrapperWant = "int: 6\n" +
	"str: TypeError: <closure> expects int for parameter 'x', got string\n" +
	"sub: TypeError: <closure> expects int for parameter 'x', got string\n" +
	"value: TypeError: <closure> expects int for parameter 'x', got string\n" +
	"reflect: TypeError: <closure> expects int for parameter 'x', got string\n" +
	"static: TypeError: <closure> expects int for parameter 'x', got string\n" +
	"staticValue: TypeError: <closure> expects int for parameter 'x', got string\n" +
	"top: TypeError: <closure> expects int for parameter 'x', got string\n" +
	"topValue: TypeError: <closure> expects int for parameter 'x', got string\n"

func TestParityDecoratedOverloadRunsWrapper(t *testing.T) {
	source := "import io;\nimport reflect;\n" + decoratedOverloadWrapperDecls + decoratedOverloadWrapperProgram
	ev, vm := parityOutputs(t, source)
	if ev != decoratedOverloadWrapperWant {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, decoratedOverloadWrapperWant)
	}
	if vm != decoratedOverloadWrapperWant {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, decoratedOverloadWrapperWant)
	}
}

func TestParityImportedDecoratedOverloadRunsWrapper(t *testing.T) {
	dir := t.TempDir()
	donor := "module wrapdonor;\n" + strings.NewReplacer("func doubler", "export func doubler", "class ", "export class ", "@doubler func top", "@doubler export func top").Replace(decoratedOverloadWrapperDecls)
	if err := os.WriteFile(filepath.Join(dir, "wrapdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import io;\nimport reflect;\nfrom wrapdonor import Svc, SubSvc, top;\n" + decoratedOverloadWrapperProgram
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != decoratedOverloadWrapperWant {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, decoratedOverloadWrapperWant)
	}
	if vm != decoratedOverloadWrapperWant {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, decoratedOverloadWrapperWant)
	}
}
