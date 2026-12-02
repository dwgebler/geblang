package bytecode_test

import "testing"

const genericInterfaceArgsSource = `import io;
interface Holder<T> { func get(): T; }
interface Titled<A> extends Holder<A> {}
class IntT implements Holder<int> { func get(): int { return 1; } }
class TT implements Titled<int> { func get(): int { return 1; } }
class Sub extends IntT {}
class Raw<T> implements Holder<T> { func get(): T { return null; } }
type HS = Holder<string>;
type HI = Holder<int>;
func dyn(any v): any { return v; }
func p(Holder<string> h): string { return "p"; }
func r(any v): Holder<string> { return dyn(v); }
class F { Holder<string> h; }
func show(string label, any f): void {
    try { f(); io.println(label + ": accepted"); } catch (Error e) { io.println(label + ": " + e.message); }
}
show("decl", func(): void { Holder<string> a = dyn(IntT()); });
show("declok", func(): void { Holder<int> a = dyn(IntT()); });
show("param", func(): void { p(dyn(IntT())); });
show("ret", func(): void { r(IntT()); });
show("field", func(): void { F f = F(); f.h = dyn(IntT()); });
show("cast", func(): void { let x = dyn(IntT()) as Holder<string>; });
show("castok", func(): void { let x = dyn(IntT()) as Holder<int>; });
show("extends", func(): void { Holder<string> a = dyn(TT()); });
show("extendsT", func(): void { Titled<string> a = dyn(TT()); });
show("sub", func(): void { Holder<string> a = dyn(Sub()); });
show("alias", func(): void { HS a = dyn(IntT()); });
show("aliasok", func(): void { HI a = dyn(IntT()); });
show("raw", func(): void { Holder<string> a = dyn(Raw()); });
show("rawbound", func(): void { Holder<string> a = dyn(Raw<int>()); });
io.println(IntT() instanceof Holder<string>);
io.println(IntT() instanceof Holder<int>);
io.println(TT() instanceof Holder<int>);
io.println(TT() instanceof Holder<string>);
io.println(Sub() instanceof Holder<string>);
io.println(Raw() instanceof Holder<string>);
io.println(Raw<int>() instanceof Holder<string>);
io.println(dyn(IntT()) instanceof HS);
io.println(dyn(IntT()) instanceof HI);
io.println(dyn(IntT()) instanceof ?Holder<string>);
any v = IntT();
io.println(match (v) {
    case Holder<string> s => "match string";
    case Holder<int> i => "match int";
    default => "none";
});
`

func TestParityGenericInterfaceArgumentsEnforced(t *testing.T) {
	ev, vm := parityOutputs(t, genericInterfaceArgsSource)
	want := "decl: type error: cannot assign IntT to Holder<string>\n" +
		"declok: accepted\n" +
		"param: p expects Holder<string> for parameter 'h', got IntT\n" +
		"ret: r expects Holder<string> return, got IntT\n" +
		"field: cannot assign IntT to Holder<string> field F.h\n" +
		"cast: cannot cast IntT to Holder<string>\n" +
		"castok: accepted\n" +
		"extends: type error: cannot assign TT to Holder<string>\n" +
		"extendsT: type error: cannot assign TT to Titled<string>\n" +
		"sub: type error: cannot assign Sub to Holder<string>\n" +
		"alias: type error: cannot assign IntT to Holder<string>\n" +
		"aliasok: accepted\n" +
		"raw: accepted\n" +
		"rawbound: type error: cannot assign Raw<int> to Holder<string>\n" +
		"false\n" +
		"true\n" +
		"true\n" +
		"false\n" +
		"false\n" +
		"true\n" +
		"false\n" +
		"false\n" +
		"true\n" +
		"false\n" +
		"match int\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
