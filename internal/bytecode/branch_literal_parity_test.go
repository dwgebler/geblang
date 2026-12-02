package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const branchLiteralSource = `import io;

int n = 3;
any an = 3;
bool yes = true;

class A {
    float fld = null ?? 1;
    float viaMatch = match (n) { case 3 => 2; default => 0; };
    static float st = 0f;
    func A(float c = 0f) { if (c != 0f) { this.fld = c; } }
    func f(float x): string { return "f ${x}"; }
    func d(decimal x): string { return "d ${x}"; }
    func viaThis(): string { return this.f(null ?? 4); }
    func viaThisMatch(): string { return this.f(match (n) { case 3 => 5; default => 0; }); }
    func setFld(bool lit): void { this.fld = lit ? 6 : an; }
    func setNested(): void { this.fld = null ?? (yes ? 7 : an); }
}
class B extends A {
    func viaParent(): string { return this.f(null ?? 8); }
}
class O {
    func pick(float x): string { return "float ${x}"; }
    func pick(string x): string { return "string ${x}"; }
    func both(float x): string { return "float ${x}"; }
    func both(int x): string { return "int ${x}"; }
}

func g(float x): string { return "g ${x}"; }
func r(): float { return match (n) { case 3 => 9; default => 0; }; }

func attempt(string label, callable body): void {
    try {
        io.println("${label}: ${body()}");
    } catch (Error e) {
        io.println("${label}: ${e.class} ${e.message}");
    }
}

any dyn = A();
A a = A();
B b = B();
any o = O();
attempt("this", func(): string { return a.viaThis(); });
attempt("thisMatch", func(): string { return a.viaThisMatch(); });
attempt("inherited", func(): string { return b.viaParent(); });
attempt("dyn", func(): string { return dyn.f(null ?? 4); });
attempt("dynLiteralBranch", func(): string { return dyn.f(yes ? an : 4); });
attempt("dynFalseBranch", func(): string { return dyn.f(yes ? 4 : an); });
attempt("dynVarBranch", func(): string { return dyn.f(false ? 4 : an); });
attempt("dynMatch", func(): string { return dyn.d(match (n) { case 3 => 4; default => 0; }); });
attempt("dynNamed", func(): string { return dyn.f(x: null ?? 4); });
attempt("ctor", func(): string { return "${A(null ?? 3).fld}"; });
attempt("free", func(): string { return g(match (n) { case 3 => 4; default => 0; }); });
attempt("return", func(): string { return "${r()}"; });
attempt("decl", func(): string { float v = match (n) { case 3 => 4; default => 0; }; return "${v}"; });
attempt("defaults", func(): string { return "${a.fld} ${a.viaMatch}"; });
attempt("fieldLit", func(): string { a.setFld(true); return "${a.fld}"; });
attempt("fieldVar", func(): string { a.setFld(false); return "${a.fld}"; });
attempt("fieldNested", func(): string { a.setNested(); return "${a.fld}"; });
attempt("dynField", func(): string { dyn.fld = match (n) { case 3 => 5; default => 0; }; return "${dyn.fld}"; });
attempt("staticField", func(): string { A.st = yes ? 6 : an; return "${A.st}"; });
attempt("overloadRetry", func(): string { return o.pick(null ?? 4); });
attempt("overloadInt", func(): string { return o.both(null ?? 4); });
attempt("overloadVar", func(): string { return o.pick(null ?? an); });
`

func TestParityIntLiteralBranchesWidenLikeBareLiterals(t *testing.T) {
	ev, vm := parityOutputs(t, branchLiteralSource)
	want := `this: f 4
thisMatch: f 5
inherited: f 8
dyn: f 4
dynLiteralBranch: TypeError A.f expects float for parameter 'x', got int
dynFalseBranch: f 4
dynVarBranch: TypeError A.f expects float for parameter 'x', got int
dynMatch: d 4.0
dynNamed: f 4
ctor: 3
free: g 4
return: 9
decl: 4
defaults: 1 2
fieldLit: 6
fieldVar: TypeError cannot assign int to float field A.fld
fieldNested: 7
dynField: 5
staticField: 6
overloadRetry: float 4
overloadInt: int 4
overloadVar: RuntimeError no matching overload for O.pick
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

const branchLiteralModule = `module branchlit.shapes;

export class Shape {
    func scale(float k): string { return "scale ${k}"; }
}

export func scaled(Shape s, bool lit): string {
    return s.scale(lit ? 2 : null ?? 3);
}
`

const branchLiteralModuleSource = `import io;
import branchlit.shapes as shapes;

class Square extends shapes.Shape {
    func area(): string { return this.scale(null ?? 4); }
}

any s = Square();
io.println(Square().area());
io.println(s.scale(match (1) { case 1 => 5; default => 0; }));
io.println(shapes.scaled(shapes.Shape(), true));
io.println(shapes.scaled(shapes.Shape(), false));
`

func TestParityIntLiteralBranchesAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "branchlit"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "branchlit", "shapes.gb"), []byte(branchLiteralModule), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, branchLiteralModuleSource)
	want := "scale 4\nscale 5\nscale 2\nscale 3\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
