package bytecode_test

import "testing"

func TestEnumMethodDecoratorsOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
list<string> seen = [];
func plus(any next): any { return func(int x): int { return next(x) + 1; }; }
func times(any next): any { return func(int x): int { return next(x) * 10; }; }
func note(any next, string label): any { seen.push(label); return next; }
func collect(any next): any { return func(int n): any { let out = []; for (v in next(n)) { out.push(v); } return out; }; }
func asyncWrap(any next): any { return async func(int x): any { return next(x) + 100; }; }
io.println("before");
enum Size { Small, Large(int);
    /** Adds. */
    @plus @times func add(int x): int { return x + this.weight(); }
    @note("first") @Route("/s") func first(): string { return this.variant; }
    @note("second") func weight(): int { return match (this) { case Size.Small => 1; case Size.Large(int n) => n; }; }
    @plus async func later(int x): int { return x * this.weight(); }
    @asyncWrap async func viaAsync(int x): int { return x + this.weight(); }
    @collect func upTo(int n): int { for (i in 0..<n) { yield i + this.weight(); } }
    @plus func boom(int x): int { throw ValueError("boom ${this.variant}"); }
}
io.println(seen);
io.println(Size.Small.add(1));
io.println(Size.Large(5).add(1));
let add = Size.Large(2).add;
io.println(add(3));
io.println([1, 2].map(Size.Small.add));
io.println(reflect.method(Size.Large(3), "add")(1));
io.println(await Size.Large(3).later(2));
let later = Size.Small.later;
io.println(await later(4));
io.println(await Size.Large(2).viaAsync(1));
io.println(Size.Large(10).upTo(2));
let names = [];
for (d in reflect.decorators(Size.Small.first)) { names.push(d["name"]); }
io.println(names);
io.println(reflect.doc(Size.Small.add));
try { Size.Large(1).boom(1); } catch (ValueError e) { io.println(e.message); }
io.println(seen);
`
	ev, vm := parityModuleOutputs(t, map[string]string{}, source)
	want := "before\n[\"first\", \"second\"]\n21\n61\n51\n[21, 31]\n41\n7\n5\n103\n[10, 11]\n[\"note\", \"Route\"]\nAdds.\nboom Large\n[\"first\", \"second\"]\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestEnumMethodDecoratorsCrossModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"emddonor.gb": `module emddonor;
export func plusOne(any next): any { return func(int x): int { return next(x) + 1; }; }
export interface Scaled { func factor(): int; func scaledBy(int x): int { return x * this.factor(); } }
export enum Level implements Scaled { Low, High;
    @plusOne func lift(int x): int { return x + this.factor(); }
    @Doc("f") func factor(): int { return this.variant == "Low" ? 1 : 10; }
    @plusOne async func later(int x): int { return x * this.factor(); }
}
`}
	source := `import io;
import reflect;
import emddonor;
from emddonor import plusOne;
enum Local implements emddonor.Scaled { One, Two;
    @plusOne func lift(int x): int { return x + this.factor(); }
    func factor(): int { return this.variant == "One" ? 1 : 2; }
}
io.println(emddonor.Level.High.lift(1));
let lift = emddonor.Level.Low.lift;
io.println(lift(1));
io.println(reflect.method(emddonor.Level.High, "lift")(2));
io.println(await emddonor.Level.High.later(3));
io.println(emddonor.Level.High.scaledBy(2));
io.println(reflect.decorators(emddonor.Level.Low.factor)[0]["name"]);
io.println(Local.Two.lift(1));
let llift = Local.One.lift;
io.println(llift(1));
`
	ev, vm := parityModuleOutputs(t, modules, source)
	want := "12\n3\n13\n31\n20\nDoc\n4\n3\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestEnumMethodDecoratorsRunBeforeEnumIsBoundOnBothBackends(t *testing.T) {
	source := `import io;
func peek(any next): any {
    try { io.println("${Size.A}"); } catch (Error e) { io.println(e.message); }
    return next;
}
io.println(1);
enum Size { A;
    @peek func m(): int { return 2; }
}
io.println(Size.A.m());
`
	ev, vm := parityModuleOutputs(t, map[string]string{}, source)
	want := "1\n\"Size\" is not declared\n2\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
