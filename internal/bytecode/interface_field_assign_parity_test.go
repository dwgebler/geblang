package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityInterfaceFieldsAssignableFromOutside(t *testing.T) {
	dir := t.TempDir()
	donor := "module ifadonor;\nexport interface Named {\n    string tag;\n}\nexport interface Counted extends Named {\n    int n;\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "ifadonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import reflect;
import ifadonor;
interface Named {
    string tag;
}
interface Counted extends Named {
    int n;
}
class Direct implements Named {}
class Deep implements Counted {}
class Remote implements ifadonor.Counted {}
class Sub extends Deep {}
let d = Direct();
d.tag = "a";
let e = Deep();
e.tag = "b";
e.n = 1;
e.n += 2;
let r = Remote();
r.tag = "c";
r.n = 3;
r.n *= 2;
let s = Sub();
s.n = 4;
s.n -= 1;
io.println("${d.tag} ${e.tag}${e.n} ${r.tag}${r.n} ${s.n}");
try {
    any bad = "x";
    r.n = bad;
} catch (TypeError err) {
    io.println(err.message);
}
io.println(reflect.fields(Remote).map(func(any f): string { return f["name"] + ":" + f["type"]; }));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "a b3 c6 3\ncannot assign string to int field Remote.n\n[\"n:int\", \"tag:string\"]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
