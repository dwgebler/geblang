package bytecode_test

import "testing"

func TestReflectResolvesImportedTypeAliases_MatchOnBothBackends(t *testing.T) {
	// Arrange
	dir := moduleDirFor(t, map[string]string{
		"rakinds": `module rakinds;
export class Widget { int n; func Widget() { this.n = 1; } }
export interface Shape { func area(): int; }
export enum Hue { Red, Blue }
`,
		"raliases": `module raliases;
import rakinds as k;
export type W = k.Widget;
export type S = k.Shape;
export type H = k.Hue;
export type Num = int;
`,
		"rauser": `module rauser;
import raliases;
from raliases import W, Num;
from raliases import W as Wid;
export interface Maker {
    func make(Num n): W;
}
export class Shop implements Maker {
    func Shop(Wid seed) {}
    func make(Num n): W { return W(); }
    static func build(?Wid w): list<Wid> { return []; }
}
export func top(W | string a, dict<string, Wid> b): ?raliases.W { return null; }
`,
	})
	source := `import io;
import reflect;
import rauser as u;
from raliases import W, S, H, Num;
from raliases import W as Wid;
func local(W a, S b, H c, Num d, ?Wid e, list<W> f): Num { return 1; }
func show(string label, any fn): void {
    io.println("${label}: ${reflect.parameters(fn).map((any p) => p["type"])} -> ${reflect.returnType(fn)}");
}
show("local", local);
show("top", u.top);
show("method", reflect.method(u.Shop, "make"));
show("static", reflect.staticMethod(u.Shop, "build"));
for (m in reflect.interfaceMethods(u.Maker)) {
    io.println("iface: ${m["parameters"].map((any p) => p["type"])} -> ${m["returnType"]}");
}
io.println("ctor: ${reflect.constructors(u.Shop)[0].map((any p) => p["type"])}");
`
	want := `local: ["rakinds.Widget", "rakinds.Shape", "rakinds.Hue", "int", "?rakinds.Widget", "list<rakinds.Widget>"] -> int
top: ["rakinds.Widget | string", "dict<string, rakinds.Widget>"] -> ?rakinds.Widget
method: ["int"] -> rakinds.Widget
static: ["?rakinds.Widget"] -> list<rakinds.Widget>
iface: ["int"] -> rakinds.Widget
ctor: ["rakinds.Widget"]
`

	// Act
	evalOut, vmOut := parityOutputsModulesDir(t, dir, source)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
