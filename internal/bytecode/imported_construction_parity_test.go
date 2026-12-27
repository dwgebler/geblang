package bytecode_test

import "testing"

func TestImportedConstruction_AgreesForEveryWayToNameTheClass(t *testing.T) {
	modules := map[string]string{"shapes.gb": `module shapes;
export class Point { int a; float b; func Point(int a, float b) { this.a = a; this.b = b; } func show(): string { return "${this.a} ${typeof(this.b)}"; } }
export class Pick { string s; func Pick(int a) { this.s = "int"; } func Pick(string a) { this.s = "string"; } }
export class Runs { any f; func Runs(callable f) { this.f = f; } func run(int n): any { let f = this.f; return f(n); } }
export class Holds { list<int> xs; func Holds(list<int> xs) { this.xs = xs; this.xs.push(9); } }
export class Box<T> { T v; func Box(T v) { this.v = v; } func show(): string { return "${typeof(this.v)}"; } }
export class Fails { func Fails(int n) { throw ValueError("no ${n}"); } }
`}
	const prelude = `import io;
import shapes;
from shapes import Point, Pick, Runs, Holds, Box, Fails;
class Scale { int factor = 2; func twice(int n): int { return n * this.factor; } }
func plus(int n): int { return n + 1; }
int factor = 5; list<int> xs = [1]; any text = "s";
`
	for name, tc := range map[string]struct{ named, qualified, stored, want string }{
		"int literal widens":       {`Point p = Point(1, 2); io.println(p.show());`, `Point p = shapes.Point(1, 2); io.println(p.show());`, `let k = Point; Point p = k(1, 2); io.println(p.show());`, "1 float\n"},
		"overload":                 {`Pick p = Pick("a"); io.println(p.s);`, `Pick p = shapes.Pick("a"); io.println(p.s);`, `let k = Pick; Pick p = k("a"); io.println(p.s);`, "string\n"},
		"function argument":        {`Runs r = Runs(plus); io.println(r.run(3));`, `Runs r = shapes.Runs(plus); io.println(r.run(3));`, `let k = Runs; Runs r = k(plus); io.println(r.run(3));`, "4\n"},
		"closure argument":         {`let r = Runs(func(int n): int { return n * factor; }); io.println(r.run(3));`, `let r = shapes.Runs(func(int n): int { return n * factor; }); io.println(r.run(3));`, `let k = Runs; let r = k(func(int n): int { return n * factor; }); io.println(r.run(3));`, "15\n"},
		"method argument":          {`Runs r = Runs(Scale().twice); io.println(r.run(3));`, `Runs r = shapes.Runs(Scale().twice); io.println(r.run(3));`, `let k = Runs; Runs r = k(Scale().twice); io.println(r.run(3));`, "6\n"},
		"shared list":              {`Holds h = Holds(xs); io.println("${xs}");`, `Holds h = shapes.Holds(xs); io.println("${xs}");`, `let k = Holds; Holds h = k(xs); io.println("${xs}");`, "[1, 9]\n"},
		"written type argument":    {`let b = Box<float>(1); io.println(b.show());`, `let b = shapes.Box<float>(1); io.println(b.show());`, `let k = Box; let b = k<float>(1); io.println(b.show());`, "float\n"},
		"error in constructor":     {`try { Fails(3); } catch (Error e) { io.println(e.message); }`, `try { shapes.Fails(3); } catch (Error e) { io.println(e.message); }`, `let k = Fails; try { k(3); } catch (Error e) { io.println(e.message); }`, "no 3\n"},
		"argument of a wrong type": {`try { Point(text, 1); } catch (Error e) { io.println(e.message); }`, `try { shapes.Point(text, 1); } catch (Error e) { io.println(e.message); }`, `let k = Point; try { k(text, 1); } catch (Error e) { io.println(e.message); }`, "Point expects int for parameter 'a', got string\n"},
	} {
		for form, statement := range map[string]string{"named": tc.named, "qualified": tc.qualified, "stored": tc.stored} {
			t.Run(name+"/"+form, func(t *testing.T) {
				evaluated, compiled := parityModuleOutputs(t, modules, prelude+statement)
				if evaluated != tc.want {
					t.Fatalf("evaluator printed %q, want %q", evaluated, tc.want)
				}
				if compiled != tc.want {
					t.Fatalf("vm printed %q, want %q", compiled, tc.want)
				}
			})
		}
	}
}
