package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const constParamErrorBody = `
func rethrow(const BaseErr e): void { throw e; }
func inspect(const any e): void {
    io.println("${e instanceof RuntimeError} ${e.message} ${e.code}");
}
class Thrower {
    func fire(const BaseErr e): void { throw e; }
}
class Holder {
    any held;
    func Holder(const BaseErr e) { this.held = e; }
}
func typed(const Box<int> b): void { io.println("${b instanceof Box<int>} ${b instanceof Box<string>}"); }
func idOf(const Acc a): string {
    try {
        a.id = "z";
    } catch (ImmutableError e) {
        io.println("const frozen");
    }
    return a.id;
}

try { rethrow(BaseErr("func", 1)); } catch (BaseErr e) { io.println("caught ${e.message} ${e.code}"); }
try { rethrow(SubErr("sub", 2)); } catch (SubErr e) { io.println("caught ${e.message} ${e.code}"); }
try { Thrower().fire(SubErr("method", 3)); } catch (BaseErr e) { io.println("caught ${e.message}"); }
try { throw Holder(BaseErr("ctor", 4)).held; } catch (RuntimeError e) { io.println("caught ${e.message}"); }
inspect(SubErr("inspect", 5));
let lambda = func(const BaseErr e): void { throw e; };
try { lambda(BaseErr("lambda", 6)); } catch (BaseErr e) { io.println("caught ${e.message}"); }
typed(Box<int>(1));
io.println(idOf(Acc("a1")));
let orig = BaseErr("orig", 7);
try { rethrow(orig); } catch (BaseErr e) { io.println(e.code); }
orig.code = 8;
io.println(orig.code);
`

const constParamErrorClasses = `
class BaseErr extends RuntimeError {
    int code;
    func BaseErr(string m, int code) { parent(m); this.code = code; }
}
class SubErr extends BaseErr {
    func SubErr(string m, int code) { parent(m, code); }
}
`

const constParamErrorShared = `
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
}
class Acc {
    @immutable string id;
    func Acc(string id) { this.id = id; }
}
`

const constParamErrorWant = "caught func 1\ncaught sub 2\ncaught method\ncaught ctor\ntrue inspect 5\ncaught lambda\ntrue false\nconst frozen\na1\n7\n8\n"

func TestParityConstParamKeepsErrorState(t *testing.T) {
	source := "import io;\n" + constParamErrorClasses + constParamErrorShared + constParamErrorBody
	ev, vm := parityOutputs(t, source)
	if ev != constParamErrorWant || vm != constParamErrorWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, constParamErrorWant)
	}
}

func TestParityConstParamKeepsErrorStateAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "constp"), 0o755); err != nil {
		t.Fatal(err)
	}
	module := `module constp.errs;

export class BaseErr extends RuntimeError {
    int code;
    func BaseErr(string m, int code) { parent(m); this.code = code; }
}

export func rethrowFrom(const BaseErr e): void { throw e; }
`
	if err := os.WriteFile(filepath.Join(dir, "constp", "errs.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import constp.errs as errs;
class BaseErr extends errs.BaseErr {
    func BaseErr(string m, int code) { parent(m, code); }
}
class SubErr extends BaseErr {
    func SubErr(string m, int code) { parent(m, code); }
}
` + constParamErrorShared + constParamErrorBody + `
try { errs.rethrowFrom(SubErr("across", 9)); } catch (SubErr e) { io.println("caught ${e.message} ${e.code}"); }
`
	want := constParamErrorWant + "caught across 9\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
