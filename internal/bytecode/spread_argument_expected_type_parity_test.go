package bytecode_test

import "testing"

const overloadedByReturn = `
import io;
class Shape { }
class Round extends Shape { }
func make(int n): Shape { io.println("shape"); return Shape(); }
func make(int n): Round { io.println("round"); return Round(); }
func size(int n): Shape { io.println("int"); return Shape(); }
func size(float n): Round { io.println("float"); return Round(); }
`

func TestSpreadArgument_BesideItAnOverloadGetsTheParameterType(t *testing.T) {
	cases := []struct{ name, program, want string }{
		{"function", `func take(Round r, int n): void { }
take(make(1), ...[1]); take(size(1), ...[1]); take(size(1), ...{"n": 1}); take(...[], r: make(1), n: 1);`, "round\nfloat\nfloat\nround\n"},
		{"function with the wider type", `func take(Shape s, int n): void { } take(make(1), ...[1]);`, "shape\n"},
		{"overloads that agree on the parameter", `func take(Round r, int n): void { } func take(Round r, string s): void { }
take(make(1), ...[1]); take(size(1), ...["a"]);`, "round\nfloat\n"},
		{"variadic parameter", `func take(Round ...r): void { } take(make(1), size(1), ...[Round()]);`, "round\nfloat\n"},
		{"written type argument", `func take<T>(T t, Round r, int n): void { } take<int>(1, make(1), ...[1]);`, "round\n"},
		{"static method", `class C { static func take(Round r, int n): void { } } C.take(make(1), ...[1]); C.take(size(1), ...{"n": 1});`, "round\nfloat\n"},
		{"inherited static method", `class C { static func take(Round r, int n): void { } } class D extends C { } D.take(make(1), ...[1]);`, "round\n"},
		{"constructor", `class C { func C(Round r, int n) { } } C(make(1), ...[1]); C(r: size(1), ...{"n": 1});`, "round\nfloat\n"},
		{"parent constructor", `class C { func C(Round r, int n) { } } class D extends C { func D() { parent(make(1), ...[1]); } } D();`, "round\n"},
		{"parent method", `class C { func take(Round r, int n): void { } } class D extends C { func go(): void { parent.take(make(1), ...[1]); parent.take(r: size(1), ...{"n": 1}); } } D().go();`, "round\nfloat\n"},
		{"generic parent", `class C<T> { func C(T t, int n) { } func take(T t, int n): void { } } class D extends C<Round> { func D() { parent(make(1), ...[1]); } func go(): void { parent.take(size(1), ...[1]); } } D().go();`, "round\nfloat\n"},
		{"literal in a branch", `let yes = true; func take(Round r, int n): void { } take(yes ? size(1) : size(2), ...[1]);`, "float\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, vm := parityOutputs(t, overloadedByReturn+tc.program)

			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}

func TestSpreadArgument_AfterItAPositionSaysNothing(t *testing.T) {
	const program = overloadedByReturn + `
func take(int n, Round r): void { }
try { take(...[1], make(1)); } catch (Error e) { io.println(e.message); }
func odd(Round r, int n): void { }
func odd(Shape s, string t): void { }
try { odd(make(1), ...[1]); } catch (Error e) { io.println(e.message); }
`
	const want = "ambiguous overload for make\nambiguous overload for make\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestSpreadArgument_ParentWithAnImportedAncestor(t *testing.T) {
	modules := map[string]string{"lib.gb": `module lib;
import io;
export class Top { func take(string s, int n): void { io.println("top"); } }
`}
	const program = overloadedByReturn + `
import lib;
class Mid extends lib.Top { func Mid(Round r, int n) { } func own(Round r, int n): void { } }
class Low extends Mid {
    func Low() { parent(make(1), ...[1]); }
    func go(): void { parent.take("a", ...[1]); }
}
Low().go();
`
	const want = "round\ntop\n"

	ev, vm := parityModuleOutputs(t, modules, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestSpreadArgument_AnOpenTypeParameterExpectsNothing(t *testing.T) {
	const program = `
import io;
func own(int n): int { return n; }
func own(float n): float { return n; }
func keep<T>(T t, int n): string { return "${typeof(t)}"; }
class Keep<T> { string s; func Keep(T t, int n) { this.s = "${typeof(t)}"; } }
int n = 1;
io.println(keep(...[], t: own(n), n: 1));
io.println(Keep(...[], t: own(n), n: 1).s);
`
	const want = "int\nint\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
