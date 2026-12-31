package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func methodValueDiags(diags []Diagnostic) []string {
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError && strings.Contains(d.Message, "is a method value (func)") {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestCheck_MethodCalledOnUncalledMethod_IsFlagged(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	writeCheckModules(t, dir, map[string]string{
		"remote.gb": "module remote;\nexport class Remote {\n    func addr(): string {\n        return \"a:b\";\n    }\n}\nexport class RemoteSub extends Remote {}\n",
	})
	file := filepath.Join(dir, "main.gb")
	src := `import remote;
class Box {
    func addr(): string {
        return "a:b";
    }
}
class SubBox extends Box {}
let box = Box();
let a = box.addr.split(":");
let b = SubBox().addr.length();
let c = remote.Remote().addr.split(":");
let d = remote.RemoteSub().addr.trim();
let held = box.addr;
let e = held.toString();
`

	// Act
	_, diags := Source(file, src, classCheckOpts(dir))

	// Assert
	got := methodValueDiags(diags)
	for _, want := range []string{"box.addr", "SubBox().addr", "remote.Remote().addr", "remote.RemoteSub().addr", "held is"} {
		found := false
		for _, g := range got {
			found = found || strings.HasPrefix(g, want)
		}
		if !found {
			t.Errorf("no method-value diagnostic for %s in %v", want, got)
		}
	}
}

func TestCheck_MethodCalledOnFieldOrCalledMethod_IsNotFlagged(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `class Box {
    string v = "a:b";
    func addr(): string {
        return this.v;
    }
    func parts(): list<string> {
        return this.addr().split(":");
    }
}
let box = Box();
let a = box.v.split(":");
let b = box.addr().split(":");
let c = box.parts().length();
`

	// Act
	_, diags := Source(file, src, classCheckOpts(dir))

	// Assert
	if got := methodValueDiags(diags); len(got) != 0 {
		t.Fatalf("unexpected diagnostics: %v", got)
	}
}

func TestCheck_InvokeOnMethodValue_IsNotFlagged(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	writeCheckModules(t, dir, map[string]string{
		"remote.gb": "module remote;\nexport class Remote {\n    func add(int x): int {\n        return x;\n    }\n}\n",
	})
	file := filepath.Join(dir, "main.gb")
	src := `import remote;
class C {
    func add(int x): int {
        return x;
    }
    static func s(int x): int {
        return x;
    }
}
let c = C();
let m = c.add;
let st = C.s;
let a = m.__invoke(1);
let b = c.add.__invoke(1);
let d = st.__invoke(1);
let e = C.s.__invoke(1);
let f = remote.Remote().add.__invoke(1);
`

	// Act
	_, diags := Source(file, src, classCheckOpts(dir))

	// Assert
	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Errorf("unexpected error: %s", d.Message)
		}
	}
}

func TestCheck_FieldNamedLikeAConstructorOrMethod_IsNotFlagged(t *testing.T) {
	dir := t.TempDir()
	writeCheckModules(t, dir, map[string]string{
		"remote.gb": "module remote;\nexport class Held {\n    string held = \"\";\n    func Held() {}\n}\nexport class HeldSub extends Held {}\n",
	})
	src := `import remote;
class Data {
    string data = "";
    int Size = 3;
    static string conf = "";
    func Data() {}
    func size(): string { return ""; }
    static func Conf(): string { return ""; }
    func own(): int { return this.data.length(); }
}
class SubData extends Data { func SubData() { parent(); } }
let d = Data();
d.data.length();
SubData().data.length();
let held = d.data;
held.length();
d.data = "x";
d.Size = 4;
d.Size.toString();
Data.conf.length();
remote.Held().held.length();
remote.HeldSub().held.length();
`

	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))

	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
}

func TestCheck_MethodBesideALikeNamedField_IsStillFlagged(t *testing.T) {
	dir := t.TempDir()
	src := `class Box {
    int Size = 3;
    func Box() {}
    func size(): string { return ""; }
}
let b = Box();
b.size.length();
b.size = 4;
`

	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))

	if len(methodValueDiags(diags)) != 1 || !hasDiag(diags, "semantic", "Box.size is a method and cannot be assigned") {
		t.Fatalf("diagnostics %v", diags)
	}
}
