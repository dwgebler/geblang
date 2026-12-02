package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const genericEnumInterfaceSource = `import io;
interface Holder<T> {
    func get(): T;
    func twice(): list<T> { return [this.get(), this.get()]; }
    func accepts(T v): bool { return v instanceof T; }
}
interface Titled<A> extends Holder<A> {}
enum E implements Holder<int> { A, B; func get(): int { return 1; } }
enum W implements Titled<string> { X; func get(): string { return "x"; } }
enum R implements Holder { Q; func get(): any { return 5; } }
type HS = Holder<string>;
func dyn(any v): any { return v; }
func p(Holder<string> h): string { return "p"; }
func r(any v): Holder<string> { return dyn(v); }
func show(string label, any f): void {
    try { io.println(label + ": " + "${f()}"); } catch (Error e) { io.println(label + ": " + e.message); }
}
show("decl", func(): any { Holder<string> a = dyn(E.A); return a; });
show("declok", func(): any { Holder<int> a = dyn(E.A); return a.get(); });
show("param", func(): any { return p(dyn(E.B)); });
show("ret", func(): any { return r(E.A); });
show("alias", func(): any { HS a = dyn(E.A); return a; });
show("extends", func(): any { Holder<int> a = dyn(W.X); return a; });
show("extendsT", func(): any { Titled<int> a = dyn(W.X); return a; });
show("cast", func(): any { return dyn(E.A) as Holder<string>; });
show("castok", func(): any { return (dyn(E.A) as Holder<int>).get(); });
show("castparent", func(): any { return (dyn(W.X) as Holder).get(); });
show("raw", func(): any { Holder<string> a = dyn(R.Q); return a.get(); });
show("twice", func(): any { return E.A.twice(); });
show("wtwice", func(): any { return W.X.twice(); });
show("rtwice", func(): any { return R.Q.twice(); });
show("bound", func(): any { let f = E.B.twice; return f(); });
show("accepts", func(): any { return E.A.accepts(2); });
show("acceptsbad", func(): any { return E.A.accepts(dyn("s")); });
io.println([E.A instanceof Holder<int>, E.A instanceof Holder<string>, W.X instanceof Holder<string>, W.X instanceof Titled<int>, R.Q instanceof Holder<int>]);
any v = W.X;
io.println(match (v) { case Holder<int> i => "int"; case Holder<string> s => "string"; default => "none"; });
`

func TestParityGenericEnumInterfaceArguments(t *testing.T) {
	ev, vm := parityOutputs(t, genericEnumInterfaceSource)
	want := "decl: type error: cannot assign E to Holder<string>\n" +
		"declok: 1\n" +
		"param: p expects Holder<string> for parameter 'h', got E\n" +
		"ret: r expects Holder<string> return, got E\n" +
		"alias: type error: cannot assign E to Holder<string>\n" +
		"extends: type error: cannot assign W to Holder<int>\n" +
		"extendsT: type error: cannot assign W to Titled<int>\n" +
		"cast: cannot cast E to Holder<string>\n" +
		"castok: 1\n" +
		"castparent: x\n" +
		"raw: 5\n" +
		"twice: [1, 1]\n" +
		"wtwice: [\"x\", \"x\"]\n" +
		"rtwice: [5, 5]\n" +
		"bound: [1, 1]\n" +
		"accepts: true\n" +
		"acceptsbad: E.accepts expects int for parameter 'v', got string\n" +
		"[true, false, true, false, true]\n" +
		"string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

const genericEnumInterfaceDonor = `module holders;
export interface Holder<T> {
    func get(): T;
    func twice(): list<T> { return [this.get(), this.get()]; }
}
export enum Digit implements Holder<int> { One; func get(): int { return 1; } }
`

const genericEnumInterfaceCrossSource = `import io;
import holders as hs;
from holders import Holder, Digit;
enum Local implements hs.Holder<string> { L; func get(): string { return "l"; } }
func dyn(any v): any { return v; }
func show(string label, any f): void {
    try { io.println(label + ": " + "${f()}"); } catch (Error e) { io.println(label + ": " + e.message); }
}
show("imported", func(): any { Holder<string> a = dyn(Digit.One); return a; });
show("importedok", func(): any { hs.Holder<int> a = dyn(hs.Digit.One); return a.get(); });
show("local", func(): any { Holder<int> a = dyn(Local.L); return a; });
show("localok", func(): any { Holder<string> a = dyn(Local.L); return a.get(); });
show("idefault", func(): any { return Digit.One.twice(); });
show("ldefault", func(): any { return Local.L.twice(); });
io.println([Digit.One instanceof hs.Holder<int>, Local.L instanceof Holder<int>, Local.L instanceof hs.Holder<string>]);
`

func TestParityGenericEnumInterfaceArgumentsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "holders.gb"), []byte(genericEnumInterfaceDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, genericEnumInterfaceCrossSource)
	want := "imported: type error: cannot assign Digit to Holder<string>\n" +
		"importedok: 1\n" +
		"local: type error: cannot assign Local to Holder<int>\n" +
		"localok: l\n" +
		"idefault: [1, 1]\n" +
		"ldefault: [\"l\", \"l\"]\n" +
		"[true, false, true]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
