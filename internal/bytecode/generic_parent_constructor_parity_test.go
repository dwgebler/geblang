package bytecode_test

import (
	"fmt"
	"strings"
	"testing"
)

func genericParentDeclarations(prefix string) string {
	return prefix + `func show(any v): string { return "${typeof(v)}:${v}"; }
` + prefix + `class Holder<X> { string s = ""; func Holder(X b, int a) { list<X> made = [b]; this.s = "${X} ${show(b)} ${show(made[0])} ${show(a)}"; } }
` + prefix + `class Items<X> { string s = ""; func Items(list<X> b) { this.s = "${X} ${show(b[0])}"; } }
` + prefix + `class Filled<X> { string s = ""; func Filled(X b, X c = 7, int a = 3) { this.s = "${X} ${show(b)} ${show(c)} ${a}"; } }
` + prefix + `class Many<X> { string s = ""; func Many(int a, X ...b) { this.s = "${X} ${a}"; for (X x in b) { this.s = this.s + " " + show(x); } } }
` + prefix + `class Pair<X, Y> { string s = ""; func Pair(X b, Y c) { this.s = "${X} ${Y} ${show(b)} ${show(c)}"; } }
` + prefix + `class Maybe<X> { string s = ""; func Maybe(?X b) { this.s = "${X} ${show(b)}"; } }
` + prefix + `class Either<X> { string s = ""; func Either(X b, int a) { this.s = "number ${X} ${show(b)}"; } func Either(X b, string a) { this.s = "text ${X} ${show(b)}"; } }
`
}

// A subclass, one below it and a generic class in between all construct the parent as naming it directly does.
func TestGenericParentConstructor_BehavesLikeTheDirectConstruction(t *testing.T) {
	cases := []struct{ base, types, args, want string }{
		{"Holder", "float", "n, n", "float float:3 float:3 int:3"},
		{"Holder", "float", "1, 1", "float float:1 float:1 int:1"},
		{"Holder", "float", "late, n", "float float:3 float:3 int:3"},
		{"Holder", "float", "b: n, a: n", "float float:3 float:3 int:3"},
		{"Holder", "float", "a: 2, b: late", "float float:3 float:3 int:2"},
		{"Holder", "float", "...[n, n]", "float float:3 float:3 int:3"},
		{"Holder", "float", `...{"b": n, "a": n}`, "float float:3 float:3 int:3"},
		{"Holder", "float", "f, 1", "float float:2.5 float:2.5 int:1"},
		{"Holder", "float", `text, 1`, "TypeError: Holder expects float for parameter 'b', got string"},
		{"Holder", "decimal", "n, n", "decimal decimal:3.0 decimal:3.0 int:3"},
		{"Holder", "decimal", "b: 1, a: 1", "decimal decimal:1.0 decimal:1.0 int:1"},
		{"Holder", "int", "n, n", "int int:3 int:3 int:3"},
		{"Holder", "int", `text, 1`, "TypeError: Holder expects int for parameter 'b', got string"},
		{"Holder", "any", "n, n", "any int:3 int:3 int:3"},
		{"Items", "float", "[f]", "float float:2.5"},
		{"Items", "float", "[n]", "TypeError: Items expects list<float> for parameter 'b', got list (element at index 0 is int)"},
		{"Items", "int", "[n]", "int int:3"},
		{"Filled", "float", "n", "float float:3 float:7 3"},
		{"Filled", "decimal", "b: n", "decimal decimal:3.0 decimal:7.0 3"},
		{"Filled", "float", "c: n, b: late", "float float:3 float:3 3"},
		{"Filled", "string", "text", "TypeError: Filled expects string for parameter 'c', got int as its default value"},
		{"Many", "float", "1, n, late, 2", "float 1 float:3 float:3 float:2"},
		{"Many", "decimal", "1, ...[n]", "decimal 1 decimal:3.0"},
		{"Pair", "float, decimal", "n, late", "float decimal float:3 decimal:3.0"},
		{"Pair", "int, float", "c: n, b: 1", "int float int:1 float:3"},
		{"Maybe", "float", "n", "float float:3"},
		{"Maybe", "float", "null", "float null:null"},
		{"Either", "float", "n, n", "number float float:3"},
		{"Either", "float", `b: n, a: "a"`, "text float float:3"},
	}
	modules := map[string]string{"lib.gb": "module lib;\n" + genericParentDeclarations("export ")}
	for _, prefix := range []string{"", "lib."} {
		var program, want strings.Builder
		program.WriteString("import io;\nimport lib;\n" + genericParentDeclarations(""))
		program.WriteString("func run(func(): string make): void { try { io.println(make()); } catch (Error e) { io.println(e.class + \": \" + e.message); } }\nint n = 3; any late = 3; float f = 2.5f; any text = \"x\";\n")
		for i, tc := range cases {
			signature, passed := "int n, any late, float f, any text", "n, late, f, text"
			fmt.Fprintf(&program, "class Sub%d extends %s%s<%s> { func Sub%d(%s) { parent(%s); } }\n", i, prefix, tc.base, tc.types, i, signature, tc.args)
			fmt.Fprintf(&program, "class Below%d extends Sub%d { func Below%d(%s) { parent(%s); } }\n", i, i, i, signature, passed)
			makers := []string{fmt.Sprintf("%s%s<%s>(%s)", prefix, tc.base, tc.types, tc.args), fmt.Sprintf("Sub%d(%s)", i, passed), fmt.Sprintf("Below%d(%s)", i, passed)}
			if !strings.Contains(tc.types, ",") {
				fmt.Fprintf(&program, "class Middle%d<Y> extends %s%s<Y> { func Middle%d(%s) { parent(%s); } }\n", i, prefix, tc.base, i, signature, tc.args)
				fmt.Fprintf(&program, "class Last%d extends Middle%d<%s> { func Last%d(%s) { parent(%s); } }\n", i, i, tc.types, i, signature, passed)
				makers = append(makers, fmt.Sprintf("Middle%d<%s>(%s)", i, tc.types, passed), fmt.Sprintf("Last%d(%s)", i, passed))
			}
			for form, maker := range makers {
				fmt.Fprintf(&program, "io.print(\"%d.%d \"); run(func(): string { return %s.s; });\n", i, form, maker)
				fmt.Fprintf(&want, "%d.%d %s\n", i, form, tc.want)
			}
		}
		t.Run("base "+prefix, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, program.String())

			if ev != want.String() || vm != want.String() {
				t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want.String())
			}
		})
	}
}

func TestGenericParentConstructor_WithoutAnExplicitParentCall(t *testing.T) {
	modules := map[string]string{"lib.gb": `module lib;
export class Start<X> { string s = ""; func Start(X b = 3) { this.s = "${typeof(b)}:${b}"; } }
export class Quiet extends Start<float> { func Quiet() { } }
`}
	const program = `
import io;
import lib;
class Start<X> { string s = ""; func Start(X b = 3) { this.s = "${typeof(b)}:${b}"; } }
class Implicit extends Start<float> { func Implicit() { } }
class None extends Start<float> { }
class Empty extends Start<float> { func Empty() { parent(); } }
class Through<X> extends Start<X> { }
class Deep extends Through<decimal> { func Deep() { } }
class FarImplicit extends lib.Start<float> { func FarImplicit() { } }
class FarNone extends lib.Start<float> { }
class FarQuiet extends lib.Quiet { }
class FarDeep extends FarQuiet { func FarDeep() { } }
io.println([Implicit().s, None().s, Empty().s, Deep().s, FarImplicit().s, FarNone().s, FarQuiet().s, FarDeep().s, lib.Quiet().s]);
`
	const want = `["float:3", "float:3", "float:3", "decimal:3.0", "float:3", "float:3", "float:3", "float:3", "float:3"]` + "\n"

	ev, vm := parityModuleOutputs(t, modules, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator %s, vm %s, want %s", ev, vm, want)
	}
}

func TestGenericParentConstructor_KeepsParametersOfTheSameNameApart(t *testing.T) {
	const program = `
import io;
class Inner<X> { string s = ""; func Inner(X b) { list<X> made = [b]; this.s = "${typeof(b)} ${typeof(made)} ${b}"; } }
class Wrap<X> extends Inner<list<X>> { func Wrap(X b) { parent([b]); } }
class Fixed<X> extends Inner<float> { func Fixed(any b, X c) { parent(b); this.s = this.s + " ${X}"; } }
class Swap<Y, X> extends Inner<Y> { func Swap(any b, X c) { parent(b); this.s = this.s + " ${X}"; } }
class Raw extends Inner { func Raw(any b) { parent(b); } }
class Open<Y> extends Inner<Y> { func Open(any b) { parent(b); } }
io.println(Wrap<int>(1).s);
io.println(Fixed<string>(1, "a").s);
io.println(Swap<decimal, string>(1, "a").s);
io.println(Raw(1).s);
io.println(Raw("a").s);
io.println(Open(1).s);
io.println(Open<float>(1).s);
`
	const want = "list list [1]\nfloat list 1 string\ndecimal list 1.0 string\nint list 1\nstring list a\nint list 1\nfloat list 1\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}

func TestGenericParentConstructor_Decorated(t *testing.T) {
	const program = `
import io;
func pass(any f): any { return func(any ...a): any { return f(...a); }; }
class Base<X> { string s = ""; @pass func Base(X b, X c = 7) { this.s = "${typeof(b)} ${typeof(c)} ${X}"; } }
class Sub extends Base<float> { func Sub(any b) { parent(b); } }
class Named extends Base<float> { func Named(any b) { parent(b: b); } }
class Spread extends Base<float> { func Spread(any b) { parent(...[b, b]); } }
io.println(Base<float>(1).s);
io.println(Sub(1).s);
io.println(Named(1).s);
io.println(Spread(1).s);
try { Sub("a"); } catch (TypeError e) { io.println(e.message); }
`
	const want = "float float float\nfloat float float\nfloat float float\nfloat float float\nBase expects float for parameter 'b', got string\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}

func TestGenericConstructor_FailedArgumentLeavesTheNextCallAlone(t *testing.T) {
	const program = `
import io;
class Start<X> { func Start(X b = 3) { } }
class Sub extends Start<string> { func Sub() { parent(); } }
func name<X>(X v): string { return "${X}"; }
try { Start<string>(); } catch (TypeError e) { io.println(e.message); }
io.println(name(1));
try { Sub(); } catch (TypeError e) { io.println(e.message); }
io.println(name(1));
`
	const want = "Start expects string for parameter 'b', got int as its default value\nint\nStart expects string for parameter 'b', got int as its default value\nint\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}

// Names, spreads and positions choose alike: the written type rules out an overload whose parameter it does not take.
func TestGenericConstructor_NamedOverloadsFollowTheWrittenType(t *testing.T) {
	const box = `class Box<T> { string s = "float"; func Box(T held, int n) { this.s = "${T}"; } func Box(any held, any n) { this.s = "any"; } }
`
	cases := []struct{ types, args, want string }{
		{"Round", "shape, 1", "any"},
		{"Round", "held: shape, n: 1", "any"},
		{"Round", "n: one, held: shape", "any"},
		{"Round", `held: shape, ...{"n": 1}`, "any"},
		{"Round", `held: shape, ...{"n": 1, "other": 2}`, "any"},
		{"Round", "held: round, n: \"x\"", "any"},
		{"Round", "held: round, n: one", "ambiguous"},
		{"float", "one, one", "any"},
		{"float", "held: one, n: one", "any"},
		{"float", "n: 1, held: 1", "any"},
		{"float", "held: 1.5f, n: \"x\"", "any"},
	}
	modules := map[string]string{"lib.gb": "module lib;\nexport " + box}
	var program, want strings.Builder
	program.WriteString("import io;\nimport lib;\n" + box + `class Shape {} class Round extends Shape {}
Shape shape = Shape(); Round round = Round(); int one = 1;
func run(func(): string make): void { try { io.println(make()); } catch (Error e) { io.println(e.message.contains("ambiguous") ? "ambiguous" : e.message); } }
`)
	for i, tc := range cases {
		for j, class := range []string{"Box", "lib.Box"} {
			fmt.Fprintf(&program, "class S%d_%d extends %s<%s> { func S%d_%d() { parent(%s); } }\n", i, j, class, tc.types, i, j, tc.args)
			fmt.Fprintf(&program, "run(func(): string { return S%d_%d().s; });\n", i, j)
			want.WriteString(tc.want + "\n")
			if class == "Box" || !strings.Contains(tc.args, "...") {
				fmt.Fprintf(&program, "run(func(): string { return %s<%s>(%s).s; });\n", class, tc.types, tc.args)
				want.WriteString(tc.want + "\n")
			}
		}
	}

	ev, vm := parityModuleOutputs(t, modules, program.String())

	if ev != want.String() || vm != want.String() {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want.String())
	}
}
