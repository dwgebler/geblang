package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const interfaceDefaultArgsParitySrc = `import io;

interface Labelled {
    func label(string n): string { return "label " + n; }
}
interface Fancy extends Labelled {
    func fancy(int width, string fill = "*", string ...rest): string { return "${width}${fill}${rest.length()}"; }
}
interface Holder<T> {
    func put(T v): string { return "put ${v}"; }
}
class Thing implements Labelled {}
class Sub extends Thing {}
class Deco implements Fancy {}
class IntHolder implements Holder<int> {}
class Box<T> implements Holder<T> {}

func attempt(func f): void {
    try {
        io.println(f());
    } catch (TypeError e) {
        io.println(e.message);
    }
}

Labelled l = Sub();
io.println(Thing().label("a"));
io.println(Sub().label("b"));
io.println(l.label("c"));
io.println(Deco().fancy(1));
io.println(Deco().fancy(2, "-", "x", "y"));
io.println(Deco().fancy(width: 3, fill: "+"));
io.println(IntHolder().put(4));
io.println(Box<int>().put(5));
any bad = 1;
any word = "w";
attempt(func(): any { return Thing().label(bad); });
attempt(func(): any { return l.label(bad); });
attempt(func(): any { return IntHolder().put(word); });
attempt(func(): any { return Deco().fancy(word); });
`

func TestInterfaceDefaultArgumentsParity(t *testing.T) {
	ev, vm := parityOutputs(t, interfaceDefaultArgsParitySrc)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "label a\nlabel b\nlabel c\n1*0\n2-2\n3+0\nput 4\nput 5\n" +
		"Thing.label expects string for parameter 'n', got int\n" +
		"Thing.label expects string for parameter 'n', got int\n" +
		"IntHolder.put expects int for parameter 'v', got string\n" +
		"Deco.fancy expects int for parameter 'width', got string\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s", ev)
	}
}

func TestInterfaceDefaultArgumentsCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"ifaces.gb": "module ifaces;\n\nexport interface Labelled {\n    func label(string n): string { return \"label \" + n; }\n}\nexport interface Holder<T> {\n    func put(T v): string { return \"put ${v}\"; }\n}\n",
		"things.gb": "module things;\n\nimport ifaces;\n\nexport class Thing implements ifaces.Labelled {}\nexport class IntHolder implements ifaces.Holder<int> {}\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := `import io;
import ifaces;
import things;

class Sub extends things.Thing {}

ifaces.Labelled l = Sub();
io.println(things.Thing().label("a"));
io.println(Sub().label("b"));
io.println(l.label("c"));
io.println(things.IntHolder().put(1));
any bad = 1;
try {
    things.IntHolder().put("${bad}");
} catch (TypeError e) {
    io.println(e.message);
}
try {
    Sub().label(bad);
} catch (TypeError e) {
    io.println(e.message);
}
`
	ev, vm := parityOutputsModulesDir(t, dir, src)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "label a\nlabel b\nlabel c\nput 1\n" +
		"IntHolder.put expects int for parameter 'v', got string\n" +
		"Thing.label expects string for parameter 'n', got int\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s", ev)
	}
}
