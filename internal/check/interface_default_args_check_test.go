package check

import (
	"os"
	"path/filepath"
	"testing"
)

const interfaceDefaultArgsSrc = `interface Labelled {
    func label(string n): string { return n; }
}
interface Fancy extends Labelled {
    func fancy(int width, string fill = "*"): string { return fill; }
    func pick(int n): string;
    func pick(string s): string;
}
interface Holder<T> {
    func put(T v): string { return "put"; }
}
class Thing implements Labelled {}
class Sub extends Thing {}
class Deco implements Fancy {
    func pick(int n): string { return "int"; }
    func pick(string s): string { return "string"; }
}
class IntHolder implements Holder<int> {}
class Box<T> implements Holder<T> {}
class Override implements Labelled {
    func label(int n): string { return "o"; }
}
Labelled l = Thing();
Fancy f = Deco();
Holder<int> h = IntHolder();
`

func TestCheckInterfaceDefaultCallArguments(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	valid := interfaceDefaultArgsSrc + `let a = Thing().label("a");
let b = Sub().label("b");
let c = l.label("c");
let d = Deco().fancy(1);
let e = Deco().fancy(width: 2, fill: "+");
let g = f.pick(1);
let i = f.pick("s");
let j = IntHolder().put(1);
let k = Box<int>().put(2);
let m = h.put(3);
let n = Override().label(4);
let o = Box().put("raw");
`
	if _, diags := Source(file, valid, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("valid interface default calls must pass: %v", diags)
	}
	cases := map[string]string{
		`Thing().label(1);`:         "Thing.label expects string for parameter 'n', got int",
		`Sub().label(1);`:           "Sub.label expects string for parameter 'n', got int",
		`l.label(1);`:               "Labelled.label expects string for parameter 'n', got int",
		`Thing().label("a", "b");`:  "no matching overload for Thing.label: got (string, string)",
		`Deco().fancy("w");`:        "Deco.fancy expects int for parameter 'width', got string",
		`Deco().fancy(width: "w");`: "Deco.fancy expects int for parameter 'width', got string",
		`Deco().label(1);`:          "Deco.label expects string for parameter 'n', got int",
		`f.pick(true);`:             "no matching overload for Fancy.pick: got (bool)",
		`f.label(1);`:               "Fancy.label expects string for parameter 'n', got int",
		`IntHolder().put("x");`:     "IntHolder.put expects int for parameter 'v', got string",
		`Box<int>().put("x");`:      "Box.put expects int for parameter 'v', got string",
		`h.put("x");`:               "Holder.put expects int for parameter 'v', got string",
		`Override().label("s");`:    "Override.label expects int for parameter 'n', got string",
	}
	for call, want := range cases {
		_, diags := Source(file, interfaceDefaultArgsSrc+call+"\n", classCheckOpts(dir))
		if !diagnosticsMention(diags, want) {
			t.Errorf("%s: expected %q, got %v", call, want, diags)
		}
	}
}

func TestCheckInterfaceDefaultCallArgumentsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"ifaces.gb": "module ifaces;\n\nexport interface Labelled {\n    func label(string n): string { return n; }\n}\nexport interface Holder<T> {\n    func put(T v): string { return \"put\"; }\n}\n",
		"things.gb": "module things;\n\nimport ifaces;\n\nexport class Thing implements ifaces.Labelled {}\nexport class IntHolder implements ifaces.Holder<int> {}\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "main.gb")
	prelude := "import ifaces;\nimport things;\nclass Sub extends things.Thing {}\nifaces.Labelled l = things.Thing();\n"
	if _, diags := Source(file, prelude+"let a = things.Thing().label(\"a\");\nlet b = Sub().label(\"b\");\nlet c = l.label(\"c\");\nlet d = things.IntHolder().put(1);\n", classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("valid cross-module default calls must pass: %v", diags)
	}
	cases := map[string]string{
		`things.Thing().label(1);`:     "things.Thing.label expects string for parameter 'n', got int",
		`Sub().label(1);`:              "Sub.label expects string for parameter 'n', got int",
		`l.label(1);`:                  "ifaces.Labelled.label expects string for parameter 'n', got int",
		`things.IntHolder().put("x");`: "things.IntHolder.put expects int for parameter 'v', got string",
	}
	for call, want := range cases {
		_, diags := Source(file, prelude+call+"\n", classCheckOpts(dir))
		if !diagnosticsMention(diags, want) {
			t.Errorf("%s: expected %q, got %v", call, want, diags)
		}
	}
}
