package bytecode_test

import "testing"

func TestDictSpread_DropsNamesNoOverloadTakes(t *testing.T) {
	const members = `
    func size(int a, int b = 1): string { return "int ${a} ${b}"; }
    func size(string a): string { return "string"; }
    func pair(any a, int c = 2): string { return "a ${a} c ${c}"; }
    func pair(any a, any b): string { return "a ${a} b ${b}"; }
`
	const statics = `
    static func make(int a, int b = 1): string { return "int ${a} ${b}"; }
    static func make(string a): string { return "string"; }
    static func only(int a): string { return "only ${a}"; }
`
	modules := map[string]string{
		"far.gb": `module far;
export class Base { func one(int a): string { return "one ${a}"; } ` + members + statics + `}
export class Made { string made = ""; func Made(int a, int b = 1) { this.made = "int ${a} ${b}"; } func Made(string a) { this.made = "string"; } }
export interface Sized { ` + members + `}
export enum Level { Low; ` + members + `}
`}
	const classes = `import io;
import far;
class Base { func one(int a): string { return "one ${a}"; } ` + members + statics + `}
enum Level { Low; ` + members + `}
class Child extends Base { func size(bool a): string { return "bool"; } func up(dict<string, any> x): any { return parent.size(...x); } func one(int a): string { return parent.one(...{"a": "s"}); } }
class Near extends far.Base { func size(bool a): string { return "bool"; } static func make(bool a): string { return "bool"; } func up(dict<string, any> x): any { return parent.size(...x); } }
class Holder implements far.Sized { }
class Built extends far.Made { func Built(dict<string, any> x) { parent(...x); } }
class Swapped { string made = ""; func Swapped(float b, int a) { this.made = "float int"; } func Swapped(int c, int b) { this.made = "int int"; } }
class SwappedBelow extends Swapped { func SwappedBelow(dict<string, any> x) { parent(...x); } }
dict<string, any> x = {"b": 2, "a": 1, "extra": true};
int one = 1;
any near = Near();
`
	for name, tc := range map[string]struct{ call, want string }{
		"method":                             {`Base().size(...x)`, "int 1 2"},
		"fewest names dropped":               {`Base().pair(...x)`, "a 1 b 2"},
		"after a positional argument":        {`Base().size(5, ...{"b": 2, "extra": 1})`, "int 5 2"},
		"overloads split between modules":    {`Near().size(...x)`, "int 1 2"},
		"through any":                        {`near.size(...x)`, "int 1 2"},
		"below an imported class":            {`Near().pair(...x)`, "a 1 b 2"},
		"parent call":                        {`Child().up(x)`, "int 1 2"},
		"parent call to another module":      {`Near().up(x)`, "int 1 2"},
		"parent call, wrong type":            {`Child().one(1)`, "Base.one expects int for parameter 'a', got string"},
		"imported interface default":         {`Holder().size(...x)`, "int 1 2"},
		"enum method":                        {`Level.Low.size(...x)`, "int 1 2"},
		"imported enum method":               {`far.Level.Low.pair(...x)`, "a 1 b 2"},
		"static":                             {`Base.make(...x)`, "int 1 2"},
		"imported static":                    {`far.Base.make(...x)`, "int 1 2"},
		"static below an imported class":     {`Near.make(...x)`, "int 1 2"},
		"inherited imported static":          {`Near.only(...x)`, "only 1"},
		"method value":                       {`(Base().size)(...x)`, "int 1 2"},
		"method value over two modules":      {`(Near().size)(...x)`, "int 1 2"},
		"static value over two modules":      {`(Near.make)(...x)`, "int 1 2"},
		"imported constructor":               {`far.Made(...x).made`, "int 1 2"},
		"imported parent constructor":        {`Built(x).made`, "int 1 2"},
		"constructor chosen by name":         {`Swapped(...{"b": one, "a": one}).made`, "float int"},
		"parent constructor chosen by name":  {`SwappedBelow({"b": one, "a": one}).made`, "float int"},
		"no overload fits":                   {`Near().size(...{"extra": 1})`, "no matching overload for Near.size"},
		"direct name that nothing takes":     {`near.size(a: 1, extra: 2)`, "no matching overload for Near.size"},
		"direct name beside a spread":        {`near.size(extra: 5, ...{"a": 1})`, "no matching overload for Near.size"},
		"direct name beside a static spread": {`Near.make(extra: 5, ...{"a": 1})`, "no matching overload for Near.make"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, classes+"try { io.println("+tc.call+"); } catch (Error e) { io.println(e.message); }\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}

func TestDictSpread_ChoosesAmongOverloadsByReturnType(t *testing.T) {
	const program = `import io;
class A { } class B { }
class Maker {
    func make(int c, float d): A { io.print("both "); return A(); }
    func make(any c): B { io.print("one "); return B(); }
}
let made = Maker().make;
any n = 1;
A first = made(...{"c": n, "d": n});
B second = made(...{"c": n, "d": n});
io.println("ran");
`
	ev, vm := parityOutputs(t, program)

	if want := "both one ran\n"; ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
