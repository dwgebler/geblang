package bytecode_test

import "testing"

var defaultScopeModules = map[string]string{
	"dsbase.gb": `module dsbase;
import math;
int hits = 0;
string tag = "base";
export class Counter {
    static let total = 0;
    static func next(): int { Counter.total = Counter.total + 1; return Counter.total; }
}
class Item { int n = 3; }
func shout(string s): string { return s + (math.abs(-1) as string); }
export interface Named {
    func name(): string { hits = hits + 1; return shout(tag) + ":" + "${hits}"; }
    func counter(): int { return Counter.next(); }
    func item(Item given = Item()): Item { return given; }
}
export func hitsNow(): int { return hits; }
`,
	"dsderived.gb": `module dsderived;
import dsbase;
string tag = "derived";
export interface Labeled extends dsbase.Named {
    func label(): string { return tag + "/" + this.name(); }
}
export enum Color implements Labeled { Red, Green }
export class Mid implements Labeled {}
`,
	"dsleaf.gb": `module dsleaf;
import dsderived;
export class Leaf extends dsderived.Mid {}
`,
}

const defaultScopeSource = `import io;
import reflect;
import dsbase;
import dsderived;
import dsleaf;
string tag = "main";
int hits = -1;
class Local extends dsleaf.Leaf {}
class Direct implements dsbase.Named {}
async func later(any x): string { return x.name(); }
any l = Local();
io.println(l.label());
io.println(Direct().name());
io.println([l.counter(), Direct().counter()]);
io.println(await later(l));
io.println(dsderived.Color.Red.label());
io.println(dsderived.Color.Green.name());
any m = reflect.method(l, "label");
io.println(m());
io.println(l.item().n);
io.println(dsbase.hitsNow());
io.println(tag + "${hits}");
`

func TestParityInterfaceDefaultsRunInDeclaringModuleScope(t *testing.T) {
	dir := writeParityModules(t, defaultScopeModules)
	ev, vm := parityOutputsModulesDir(t, dir, defaultScopeSource)
	want := "derived/base1:1\n" +
		"base1:2\n" +
		"[1, 2]\n" +
		"base1:3\n" +
		"derived/base1:4\n" +
		"base1:5\n" +
		"derived/base1:6\n" +
		"3\n" +
		"6\n" +
		"main-1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
