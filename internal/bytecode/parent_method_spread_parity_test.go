package bytecode_test

import "testing"

const spreadParentClass = `class Base {
    func log(any a, any b = "-"): string { return "a=${a} b=${b}"; }
    func count(any... xs): int { return xs.length(); }
    func join(int a, int b): int { return a * 10 + b; }
    func over(int a): string { return "int"; }
    func over(string a): string { return "string"; }
    func over(int a, int b): string { return "two"; }
    func read(int a): string { return "row${a}"; }
    func read(int a): int { return a; }
    async func later(int a, int b = 3): int { return a * 10 + b; }
    func each(int a, int b = 3): generator<int> { yield a; yield b; }
}
`

const spreadParentLists = `list<any> one = [1];
list<any> two = [1, 2];
list<any> word = ["x"];
dict<string, any> both = {"a": 1, "b": 2};
dict<string, any> last = {"b": 2};
dict<string, any> extra = {"a": 1, "zz": 2};
func tell(callable run): void { try { io.println("${run()}"); } catch (Error e) { io.println(e.message); } }
`

const spreadParentBody = `
    func go(): void {
        tell(func(): any { return parent.log(...two); });
        tell(func(): any { return parent.log(...both); });
        tell(func(): any { return parent.log(1, ...last); });
        tell(func(): any { return parent.log(...one, b: 5); });
        tell(func(): any { return parent.log(...one, ...last); });
        tell(func(): any { return parent.log(...extra); });
        tell(func(): any { return parent.log(...[], 1); });
        tell(func(): any { return parent.count(...two, 3, ...one); });
        tell(func(): any { return parent.count(...[]); });
        tell(func(): any { return parent.join(...two); });
        tell(func(): any { return parent.join(1, ...one); });
        tell(func(): any { return parent.join(...one); });
        tell(func(): any { return parent.over(...one) + parent.over(...word) + parent.over(...two); });
        tell(func(): any { return parent.over(...[1.5]); });
        tell(func(): any { return parent.over(...5); });
        string text = parent.read(...one);
        int number = parent.read(...{"a": 4});
        io.println("${text} ${number}");
        tell(func(): any { return await parent.later(...one); });
        for (x in parent.each(...both)) { io.println("${x}"); }
    }
`

const spreadParentWant = `a=1 b=2
a=1 b=2
a=1 b=2
a=1 b=5
a=1 b=2
a=1 b=-
a=1 b=-
4
0
12
11
no matching overload for Base.join
intstringtwo
no matching overload for Base.over
spread argument must be a list or dict
row1 4
13
1
2
`

func TestParentMethodCall_ExpandsSpreadArguments(t *testing.T) {
	module := map[string]string{"base.gb": "module base;\nexport " + spreadParentClass}
	for name, tc := range map[string]struct{ imports, parent string }{
		"parent in this file":      {spreadParentClass, "Base"},
		"parent in another module": {"import base;\n", "base.Base"},
	} {
		t.Run(name, func(t *testing.T) {
			source := "import io;\n" + tc.imports + spreadParentLists +
				"class Child extends " + tc.parent + " {" + spreadParentBody + "}\nChild().go();\n"

			ev, vm := parityModuleOutputs(t, module, source)

			if ev != spreadParentWant || vm != spreadParentWant {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, spreadParentWant)
			}
		})
	}
}

func TestParentMethodSpread_ReachesGrandparentsDefaultsAndDecoratedMethods(t *testing.T) {
	const module = `module base;
export class Base { func join(int a, int b = 7): int { return a * 10 + b; } }
`
	const source = `import io;
import base;
func twice(callable f): callable { return func(any... xs): any { return "${f(...xs)}${f(...xs)}"; }; }
interface Named { func label(string a, string b = "z"): string { return a + b; } }
class Tagged implements Named {}
class Tag extends Tagged { func label(string a, string b = "z"): string { return parent.label(...[a]) + parent.label(...{"a": a, "b": b}); } }
class Middle extends base.Base { @twice func log(any a, any b = "-"): any { return "${a}${b}"; } }
class Child extends Middle {
    func join(int a, int b = 7): int { return parent.join(...{"b": b, "a": a}); }
    func log(any a, any b = "-"): any { return parent.log(...[a, b]); }
    func wrong(): any { return parent.join(...["x"]); }
}
io.println(Child().join(4));
io.println(Tag().label("q", "r"));
io.println(Child().log(1, 2));
try { io.println(Child().wrong()); } catch (Error e) { io.println(e.message); }
`

	ev, vm := parityModuleOutputs(t, map[string]string{"base.gb": module}, source)

	const want = "47\nqzqr\n1212\nBase.join expects int for parameter 'a', got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestDictSpread_ReachesAnImportedParentThroughASubclass(t *testing.T) {
	const module = `module base;
export class Base { string s; func Base(int a, int b = 5) { this.s = "${a}/${b}"; } static func join(int a, int b = 7): int { return a * 10 + b; } }
`
	const source = `import io;
import base;
class Child extends base.Base { func Child(dict<string, any> options) { parent(...options); } }
io.println(Child({"a": 1, "zz": 9}).s);
io.println(Child.join(...{"a": 1}));
io.println(Child.join(...[2], ...{"b": 3}));
`

	ev, vm := parityModuleOutputs(t, map[string]string{"base.gb": module}, source)

	const want = "1/5\n17\n23\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
