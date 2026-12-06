package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const cloneErrorBody = `
func report(string label, any copy): void {
    io.println("${label} ${copy instanceof RuntimeError} ${copy instanceof Error}");
    try {
        throw copy;
    } catch (RuntimeError e) {
        io.println("${label} caught ${e.message} ${typeof(e)}");
    }
}

let base = BaseErr("boom", 7);
let b2 = clone.deep(base);
io.println(b2 instanceof BaseErr);
io.println("${b2.message} ${b2.code}");
report("base", b2);
let sub = SubErr("deep", 3, "ctx");
let s2 = clone.deep(sub);
io.println(s2 instanceof BaseErr);
io.println("${s2.message} ${s2.code} ${s2.detail}");
report("sub", s2);
s2.code = 99;
io.println("${sub.code} ${s2.code}");
report("list", [BaseErr("in list", 1)].deepCopy()[0]);
report("dict", {"e": SubErr("in dict", 2, "d")}.deepCopy()["e"]);
try {
    throw BaseErr("thrown", 5);
} catch (BaseErr caught) {
    let again = clone.deep(caught);
    report("caught", again);
    io.println(again.code);
}
`

const cloneErrorClasses = `
class BaseErr extends RuntimeError {
    int code;
    func BaseErr(string m, int code) { parent(m); this.code = code; }
}

class SubErr extends BaseErr {
    string detail;
    func SubErr(string m, int code, string detail) { parent(m, code); this.detail = detail; }
}
`

const cloneErrorWant = "true\nboom 7\nbase true true\nbase caught boom BaseErr\ntrue\ndeep 3 ctx\nsub true true\nsub caught deep SubErr\n3 99\nlist true true\nlist caught in list BaseErr\ndict true true\ndict caught in dict SubErr\ncaught true true\ncaught caught thrown BaseErr\n5\n"

func TestParityCloneDeepKeepsErrorState(t *testing.T) {
	source := "import io;\nimport clone;\n" + cloneErrorClasses + cloneErrorBody
	ev, vm := parityOutputsStdlib(t, source)
	if ev != cloneErrorWant || vm != cloneErrorWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, cloneErrorWant)
	}
}

const cloneErrorModule = `module cloneerr.errs;

export class BaseErr extends RuntimeError {
    int code;
    func BaseErr(string m, int code) { parent(m); this.code = code; }
}
`

func TestParityCloneDeepKeepsErrorStateAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cloneerr"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cloneerr", "errs.gb"), []byte(cloneErrorModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import clone;
import cloneerr.errs as errs;

class BaseErr extends errs.BaseErr {
    func BaseErr(string m, int code) { parent(m, code); }
}

class SubErr extends BaseErr {
    string detail;
    func SubErr(string m, int code, string detail) { parent(m, code); this.detail = detail; }
}
` + cloneErrorBody + `
let direct = clone.deep(errs.BaseErr("module", 4));
report("module", direct);
io.println(direct instanceof errs.BaseErr);
`
	want := cloneErrorWant + "module true true\nmodule caught module BaseErr\ntrue\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
