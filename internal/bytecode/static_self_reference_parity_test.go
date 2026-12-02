package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const staticSelfRefHelpers = `import io;
func six(): int { return 6; }
func viaHelper(): int { return Cfg.a * 10; }
func peek(any fn): any {
    io.println("decorator sees ${Cfg.a}");
    return fn;
}
`

const staticSelfRefClass = `class Cfg {
    static int a = six();
    static any early = Cfg.late;
    static int b = Cfg.a + 1;
    static int fromHelper = viaHelper();
    static int fromStatic = Cfg.make();
    static Cfg inst = Cfg();
    static int fromLiteral = Cfg.lit;
    static decimal negDec = Cfg.neg;
    static int late = six() + 100;
    static int lit = 3;
    static decimal neg = -1.5;
    int v = 1;
    @peek
    func m(): int { return Cfg.b; }
    static func make(): int { return Cfg.lit + Cfg.a; }
}
class Sub extends Cfg {
    static int x = Sub.a + Cfg.b + Sub.lit;
}
`

const staticSelfRefPrint = "io.println(\"${Cfg.a} ${Cfg.early} ${Cfg.b} ${Cfg.fromHelper} ${Cfg.fromStatic} ${Cfg.inst.v} ${Cfg.fromLiteral} ${Cfg.negDec} ${Cfg.late} ${Sub.x} ${Cfg().m()}\");\n"

const staticSelfRefWant = "decorator sees 6\n6 null 7 60 9 1 3 -1.5 106 16 7\n"

func TestParityStaticInitialisersSeeTheirOwnClass(t *testing.T) {
	ev, vm := parityOutputs(t, staticSelfRefHelpers+staticSelfRefClass+staticSelfRefPrint)
	if ev != staticSelfRefWant || vm != staticSelfRefWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, staticSelfRefWant)
	}
}

func TestParityForwardLinkedStaticInitialisersSeeTheirOwnClass(t *testing.T) {
	source := staticSelfRefHelpers + `class Late extends Cfg {
    static any y = Late.a;
    static int z = Late.lit + Late.w;
    static int w = 2;
}
io.println("${Late.y} ${Late.z}");
` + staticSelfRefClass + staticSelfRefPrint + "io.println(\"${Late.y} ${Late.z} ${Late.a}\");\n"
	ev, vm := parityOutputs(t, source)
	want := "null 5\n" + staticSelfRefWant + "null 5 6\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedStaticInitialisersSeeTheirOwnClass(t *testing.T) {
	donor := "module ssrdonor;\n" + staticSelfRefHelpers + "export " + staticSelfRefClass
	dir := writeParityModules(t, map[string]string{"ssrdonor.gb": donor})
	ev, vm := parityOutputsModulesDir(t, dir, "import io;\nimport ssrdonor;\nio.println(\"${ssrdonor.Cfg.b} ${ssrdonor.Cfg.early} ${ssrdonor.Cfg.fromHelper}\");\n")
	want := "decorator sees 6\n7 null 60\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityStaticSelfReferenceKeepsOuterUseUndeclared(t *testing.T) {
	source := `import io;
func six(): int { return 6; }
func seal(any cls): any {
    try {
        io.println(Box.a);
    } catch (RuntimeError e) {
        io.println("decorator: " + e.message);
    }
    return cls;
}
try {
    io.println(Box.a);
} catch (RuntimeError e) {
    io.println("before: " + e.message);
}
@seal
class Box {
    static int a = six();
    static int b = Box.a + 1;
}
io.println(Box.b);
`
	ev, vm := parityOutputs(t, source)
	want := "before: \"Box\" is not declared\ndecorator: \"Box\" is not declared\n7\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityStaticForwardComputedIntoTypedStaticRaises(t *testing.T) {
	source := `func six(): int { return 6; }
class Bad {
    static int early = Bad.late;
    static int late = six();
}
`
	program := parser.New(lexer.New(source)).ParseProgram()
	_, evErr := evaluator.New(&bytes.Buffer{}).Eval(program)
	chunk, err := bytecode.Compile(program, []byte(source), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	vmErr := bytecode.NewVM(chunk, &bytes.Buffer{}).Run()
	want := "cannot assign null to int field Bad.early"
	if evErr == nil || vmErr == nil || !strings.Contains(evErr.Error(), want) || !strings.Contains(vmErr.Error(), want) {
		t.Fatalf("evaluator %v, vm %v, want %q", evErr, vmErr, want)
	}
}
