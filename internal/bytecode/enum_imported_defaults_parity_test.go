package bytecode_test

import "testing"

var enumDefaultsModules = map[string]string{
	"eidbase.gb": `module eidbase;
export interface Typed {
    func kind(): string;
    /** describes */
    func typed(int n, string sep = ":"): string {
        return "typed" + sep + "${n}" + sep + this.kind();
    }
    func boom(): string {
        throw ValueError("boom in " + this.kind());
    }
}
export interface Sub extends Typed {
    func sub(string s = "d"): string { return "sub " + s + " " + this.kind(); }
}
`,
	"eidmid.gb": `module eidmid;
import eidbase;
interface Local extends eidbase.Sub {
    func mid(): string { return "mid " + this.kind(); }
}
export enum Remote implements Local {
    R;
    func kind(): string { return "R"; }
    func own(int a, int b = 2): int { return a + b; }
}
export func call(any v): string {
    return v.typed(7);
}
`,
}

func TestParityEnumCallsImportedInterfaceDefaults(t *testing.T) {
	dir := writeParityModules(t, enumDefaultsModules)
	source := `import io;
import reflect;
import eidbase;
import eidmid;
enum Local implements eidbase.Sub {
    A;
    func kind(): string { return "L"; }
    func ret(int a, int b = 2): int { return a + b; }
}
io.println(Local.A.typed(1));
io.println(Local.A.typed(n: 2, sep: "-"));
io.println(Local.A.sub());
io.println(Local.A.sub(s: "x"));
io.println(Local.A.ret(b: 5, a: 1));
io.println(eidmid.Remote.R.typed(3));
io.println(eidmid.Remote.R.mid());
io.println(eidmid.Remote.R.sub(s: "y"));
io.println(eidmid.Remote.R.own(b: 4, a: 1));
io.println(eidmid.call(Local.A));
for (pair in [[Local.A, "typed"], [Local.A, "ret"], [eidmid.Remote.R, "sub"], [eidmid.Remote.R, "own"]]) {
    let r = reflect.method(pair[0], pair[1]);
    let names = reflect.parameters(r).map(func(any p): string { return p["name"]; });
    io.println("${r} ${typeof(r)} ${reflect.doc(r)} ${names}");
}
io.println(reflect.method(Local.A, "typed")(n: 6));
io.println(reflect.method(Local.A, "missing"));
try {
    Local.A.boom();
} catch (ValueError e) {
    io.println(e.message + " " + e.stackTrace().frames()[0].function());
}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "typed:1:L\ntyped-2-L\nsub d L\nsub x L\n6\ntyped:3:R\nmid R\nsub y R\n5\ntyped:7:L\n" +
		"<func typed> func describes [\"n\", \"sep\"]\n<func ret> func null [\"a\", \"b\"]\n<func sub> func null [\"s\"]\n<func own> func null [\"a\", \"b\"]\n" +
		"typed:6:L\nnull\nboom in L Local.boom\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
