package bytecode_test

import (
	"strings"
	"testing"
)

func TestWrittenTypeArguments_ValuesChooseTheOverload(t *testing.T) {
	const pair = `func m<T>(T a, int x): string { return "int ${T}"; } func m<T>(T a, string x): string { return "string ${T}"; } `
	const single = `func one<T>(T a, int x = 3): string { return "one ${T}"; } `
	const statics = `static func s<T>(T a, int x): string { return "int ${T}"; } static func s<T>(T a, string x): string { return "string ${T}"; } `
	const split = `func low<T>(T a, int x): string { return "low ${T}"; } func tail<T>(T a): string { return "above ${T}"; } `
	modules := map[string]string{
		"far.gb": `module far;
export func f<T>(T a, int x): string { return "int ${T}"; }
export func f<T>(T a, string x): string { return "string ${T}"; }
export class Base { ` + pair + single + statics + split + `}
export interface Named { ` + pair + `}
`}
	const classes = `import io;
import far;
func g<T>(T a, int x): string { return "int ${T}"; }
func g<T>(T a, string x): string { return "string ${T}"; }
func single<T>(T a, int x = 3): string { return "one ${T}"; }
class Base { ` + pair + single + `func wide<T>(T a): string { return "T"; } func wide<T>(float a): string { return "float"; } }
class Child extends Base { func up(any a, any x): any { return parent.m<string>(a, x); } func one(int a): any { return parent.one<string>(a); } }
class Near extends far.Base {
    func low<T>(T a, string x): string { return "near ${T}"; }
    func tail<T>(any ...a): string { return "tail ${T}"; }
    func up(any a, any x): any { return parent.m<string>(a, x); }
    func upNamed(any a): any { return parent.one<any>(a: a); }
}
class Holder implements far.Named { }
any n = 4;
any s = "s";
`
	for name, tc := range map[string]struct{ call, want string }{
		"function":                          {`g<string>(s, n)`, "int string"},
		"imported function":                 {`far.f<any>(n, s)`, "string any"},
		"imported function, wrong type":     {`far.f<string>(n, n)`, "TypeError f expects string for parameter 'a', got int"},
		"imported function, literal":        {`far.f<decimal>(1, n)`, "int decimal"},
		"imported function, named":          {`far.f<decimal>(a: 1, x: n)`, "int decimal"},
		"method":                            {`Base().m<string>(n, n)`, "TypeError Base.m expects string for parameter 'a', got int"},
		"imported method":                   {`far.Base().m<string>(s, n)`, "int string"},
		"inherited imported method":         {`Near().m<string>(n, n)`, "TypeError Base.m expects string for parameter 'a', got int"},
		"overloads split between modules":   {`Near().low<any>(n, n)`, "low any"},
		"own variadic overload":             {`Near().tail<string>(n)`, "tail string"},
		"interface default":                 {`Holder().m<any>(n, s)`, "string any"},
		"static":                            {`far.Base.s<string>(n, n)`, "TypeError Base.s expects string for parameter 'a', got int"},
		"inherited imported static":         {`Near.s<any>(n, s)`, "string any"},
		"spread of a single function":       {`single<string>(...[1])`, "TypeError single expects string for parameter 'a', got int"},
		"dict spread of a single function":  {`single<string>(...{"a": 1})`, "TypeError single expects string for parameter 'a', got int"},
		"spread binds the written type":     {`single<any>(...[1])`, "one any"},
		"spread to a method":                {`Base().one<any>(...[1])`, "one any"},
		"parent call":                       {`Child().up(s, n)`, "int string"},
		"parent call, wrong type":           {`Child().one(1)`, "TypeError Base.one expects string for parameter 'a', got int"},
		"parent call to another module":     {`Near().up(n, n)`, "TypeError Base.m expects string for parameter 'a', got int"},
		"value fits before the type does":   {`Base().wide<string>(n)`, "TypeError Base.wide expects string for parameter 'a', got int"},
		"named parent call":                 {`Near().upNamed(1)`, "one any"},
		"no overload takes the other value": {`Near().m<any>(n, true)`, "RuntimeError no matching overload for Near.m"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, classes+"try { io.println("+tc.call+"); } catch (Error e) { io.println(e.class + \" \" + e.message); }\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("%s: evaluator %q, vm %q, want %q", tc.call, ev, vm, tc.want)
			}
		})
	}
}

func TestWrittenTypeArguments_ReachFunctionValues(t *testing.T) {
	modules := map[string]string{
		"far.gb": `module far;
export class Base { func m<T>(T a, int x): string { return "int ${T}"; } func m<T>(T a, string x): string { return "string ${T}"; } }
`}
	const main = `import io;
import far;
func g<T>(T a, int x): string { return "int ${T}"; }
func g<T>(T a, string x): string { return "string ${T}"; }
class Near extends far.Base { }
any n = 4;
any s = "s";
let function = g;
let method = Near().m;
io.println(function<any>(n, s));
io.println(method<any>(n, n));
try { io.println(function<string>(n, n)); } catch (TypeError e) { io.println(e.message); }
try { io.println(method<string>(...[n, n])); } catch (TypeError e) { io.println(e.message); }
`
	const want = `string any
int any
g expects string for parameter 'a', got int
Base.m expects string for parameter 'a', got int
`

	ev, vm := parityModuleOutputs(t, modules, main)

	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestWrittenTypeArguments_ConvertIntsOfChosenOverload(t *testing.T) {
	const members = `func one<T>(T a, int b = 2): string { return show(a); } func two<T>(T a, int b): string { return show(a); } func two<T>(T a, string b): string { return show(a); } `
	const statics = `static func fixed<T>(T a, int b = 2): string { return show(a); } static func last<T>(int a, int b): string { return "int"; } static func last<T>(string a, T b): string { return show(b); } static func many<T>(T ...a): string { return show(a[1]); } static func nullable<T>(?T a, int b): string { return show(a); } static func either<T>(T|string a, int b): string { return show(a); } static func keeps<T>(T|int a, int b): string { return show(a); } `
	const show = `func show(any x): string { return "${typeof(x)} ${x} ${typeof(x * x)}"; } `
	modules := map[string]string{"far.gb": "module far;\n" + show + `
export class Base { ` + members + statics + `}
export interface Named { ` + members + `}
`}
	const main = `import io;
import far;
` + show + `
class Base { ` + members + statics + `}
class Child extends Base { func up(any a): string { return parent.one<float>(a) + ", " + parent.two<float>(...[a, 2]); } }
class Near extends far.Base { func up(any a): string { return parent.one<float>(a) + ", " + parent.two<float>(b: 2, a: a); } }
class Holder implements far.Named { }
int n = 3;
any v = 3;
any big = 9007199254740993;
any base = Base();
let method = Base().two;
let fixed = Base.fixed;
`
	const float, decimal = "float 3 float", "decimal 3.0 decimal"
	for call, want := range map[string]string{
		`Base().one<float>(...[n, 2])`:            float,
		`Base().one<float>(b: 2, a: v)`:           float,
		`Base().two<decimal>(v, 2)`:               decimal,
		`Child().one<float>(n, 2)`:                float,
		`Child().two<float>(...{"b": 2, "a": n})`: float,
		`Child().up(n)`:                           float + ", " + float,
		`Near().one<float>(n)`:                    float,
		`Near().up(n)`:                            float + ", " + float,
		`base.one<decimal>(3, 2)`:                 decimal,
		`method<float>(n, 2)`:                     float,
		`Holder().one<float>(...[v])`:             float,
		`Base.fixed<float>(n, 2)`:                 float,
		`Base.fixed<float>(...[v, 2])`:            float,
		`Base.last<decimal>("x", v)`:              decimal,
		`fixed<float>(v)`:                         float,
		`Child.fixed<decimal>(b: 2, a: n)`:        decimal,
		`Near.fixed<float>(v, 2)`:                 float,
		`far.Base.fixed<float>(...[n])`:           float,
		`Base.many<float>(1, v)`:                  float,
		`Base.nullable<float>(v, 2)`:              float,
		`Base.either<float>(v, 2)`:                float,
		`Base.keeps<float>(v, 2)`:                 "int 3 int",
		`Base.fixed<int>(v, 2)`:                   "int 3 int",
		`Base.fixed<any>(v, 2)`:                   "int 3 int",
		`Base.fixed<float>(big, 2)`:               "float 9.007199254740992e+15 float",
	} {
		t.Run(call, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, main+"for (i in 0..<3) { try { io.println("+call+"); } catch (Error e) { io.println(e.class + \" \" + e.message); } }\n")

			if expected := want + "\n" + want + "\n" + want + "\n"; ev != expected || vm != expected {
				t.Fatalf("%s: evaluator %q, vm %q, want %q", call, ev, vm, expected)
			}
		})
	}
}

func TestWrittenTypeArguments_HoldWhileTheArgumentsOfACallChange(t *testing.T) {
	const method = `func put<T>(T a, int b): string { return "int ${T} ${typeof(a)}"; } func put<T>(T a, string b): string { return "string ${T} ${typeof(a)}"; } func sole<T>(T a, int b): string { return "sole ${T} ${typeof(a)}"; } `
	declared := `export class Base { ` + method + strings.ReplaceAll(strings.ReplaceAll(method, "func ", "static func "), "<T>", "In<T>") + `}
export enum Mode { On; func sole<T>(T a, int b): string { return "sole ${T} ${typeof(a)}"; } }
export func put<T>(T a, int b): string { return "int ${T} ${typeof(a)}"; }
export func put<T>(T a, string b): string { return "string ${T} ${typeof(a)}"; }
`
	modules := map[string]string{"far.gb": "module far;\n" + declared}
	child := func(name, parent string) string {
		return `class ` + name + ` extends ` + parent + ` {
	func up(any v, any w): string { return parent.put<float>(v, w); }
	func upNamed(any v, any w): string { return parent.put<float>(b: w, a: v); }
	func upSole(any v, any w): string { return parent.sole<float>(v, w); }
	func upDict(any v, any w): string { return parent.put<float>(...{"b": w, "a": v}); }
}
`
	}
	main := "import io;\nimport far;\n" + strings.ReplaceAll(declared, "export ", "") + child("Child", "Base") + child("Near", "far.Base") +
		"let method = Base().put;\nlet farMethod = far.Base().put;\nlet farStatic = far.Base.soleIn;\n"
	const chosen = "int float float|string float float|int float float|refused|refused|int float float|"
	const sole = "sole float float|refused|sole float float|refused|refused|sole float float|"
	for call, want := range map[string]string{
		`Base.putIn<float>(v, w)`:                           chosen,
		`Base.putIn<float>(b: w, a: v)`:                     chosen,
		`Base.putIn<float>(...[v, w])`:                      chosen,
		`Base.putIn<float>(...{"b": w, "a": v})`:            chosen,
		`Base.soleIn<float>(v, w)`:                          sole,
		`Child.putIn<float>(v, w)`:                          chosen,
		`Near.putIn<float>(v, w)`:                           chosen,
		`Near.soleIn<float>(...{"b": w, "a": v})`:           sole,
		`far.Base.putIn<float>(v, w)`:                       chosen,
		`far.Base.soleIn<float>(b: w, a: v)`:                sole,
		`Base().put<float>(v, w)`:                           chosen,
		`Child().put<float>(...{"b": w, "a": v})`:           chosen,
		`Child().up(v, w)`:                                  chosen,
		`Child().upNamed(v, w)`:                             chosen,
		`Child().upDict(v, w)`:                              chosen,
		`Child().upSole(v, w)`:                              sole,
		`Near().put<float>(v, w)`:                           chosen,
		`Near().up(v, w)`:                                   chosen,
		`Near().upNamed(v, w)`:                              chosen,
		`Near().upDict(v, w)`:                               chosen,
		`Near().upSole(v, w)`:                               sole,
		`far.put<float>(b: w, a: v)`:                        chosen,
		`method<float>(v, w)`:                               chosen,
		`farMethod<float>(v, w)`:                            chosen,
		`farStatic<float>(v, w)`:                            sole,
		`Mode.On.sole<any>(v, w)`:                           "sole int int|refused|sole float float|refused|sole string string|sole int int|",
		`far.Mode.On.sole<any>(b: w, a: v)`:                 "sole int int|refused|sole float float|refused|sole string string|sole int int|",
		`Base.putIn<any>(v, w)`:                             "int any int|string any int|int any float|refused|int any string|int any int|",
		`Base.putIn<int>(v, w) + " " + put<string>("a", w)`: "int int int int string string|string int int string string string|refused|refused|refused|int int int int string string|",
	} {
		t.Run(call, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, main+`string seen = "";
for (pair in [[1, 2], [2, "x"], [2.5f, 2], [1, true], ["s", 2], [3, 2]]) {
	any v = pair[0]; any w = pair[1];
	try { seen = seen + `+call+` + "|"; } catch (Error e) { seen = "${seen}refused|"; }
}
io.println(seen);
`)

			if ev != want+"\n" || vm != want+"\n" {
				t.Fatalf("%s:\nevaluator %q\nvm        %q\nwant      %q", call, ev, vm, want)
			}
		})
	}
}
