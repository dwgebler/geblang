package bytecode_test

import "testing"

const writtenTypesOverloads = `import io;
func pick<T>(T a, int x): string { return "int ${T} ${typeof(a)}"; }
func pick<T>(T a, string x): string { return "string ${T} ${typeof(a)}"; }
func tell(callable run): void { try { io.println("${run()}"); } catch (Error e) { io.println(e.class + ": " + e.message); } }
any n = 4;
any s = "q";
any one = 1;
`

func TestWrittenTypeArguments_ChooseTheOverloadByAnAnyValue(t *testing.T) {
	const mismatch = "TypeError: pick expects string for parameter 'a', got int\n"
	for name, tc := range map[string]struct{ call, want string }{
		"int value":                 {"pick<int>(1, n)", "int int int\n"},
		"string value":              {"pick<int>(1, s)", "string int int\n"},
		"named":                     {"pick<int>(x: s, a: 1)", "string int int\n"},
		"list spread":               {"pick<any>(...[1, n])", "int any int\n"},
		"dict spread":               {"pick<any>(...{\"a\": 1, \"x\": s})", "string any int\n"},
		"mixed spread":              {"pick<int>(...[1], x: s)", "string int int\n"},
		"literal becomes a float":   {"pick<float>(1, n)", "int float float\n"},
		"any value widens":          {"pick<decimal>(one, s)", "string decimal decimal\n"},
		"wrong type":                {"pick<string>(1, n)", mismatch},
		"wrong type, named":         {"pick<string>(a: 1, x: n)", mismatch},
		"wrong type, spread":        {"pick<string>(...[1, n])", mismatch},
		"no overload for the value": {"pick<int>(1, flag)", "RuntimeError: no matching overload for pick\n"},
	} {
		t.Run(name, func(t *testing.T) {
			source := writtenTypesOverloads + "any flag = true;\ntell(func(): any { return " + tc.call + "; });\n"

			ev, vm := parityOutputs(t, source)

			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}

func TestWrittenTypeArguments_BreakATieBetweenGenericOverloads(t *testing.T) {
	const source = `import io;
func both<T>(T a, any x): string { return "one ${T}"; }
func both<T>(string a, T x): string { return "two ${T}"; }
any text = "a";
any n = 4;
io.println(both<int>(text, n));
io.println(both<string>(text, n));
try { io.println(both(text, n)); } catch (Error e) { io.println(e.message); }
`

	ev, vm := parityOutputs(t, source)

	const want = "two int\none string\nambiguous overload for both\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestWrittenTypeArguments_WithReturnTypesFromAnotherModule(t *testing.T) {
	const module = `module zoo;
export class Animal {}
export class Dog extends Animal {}
`
	const source = `import io;
import async;
import zoo;
func make<T>(T a, int x): zoo.Dog { io.println("int ${T}"); return zoo.Dog(); }
func make<T>(T a, string x): zoo.Animal { io.println("string ${T}"); return zoo.Animal(); }
async func later<T>(T a, int x): string { return "later int ${T}"; }
async func later<T>(T a, string x): string { return "later string ${T}"; }
func each<T>(T a, int x): generator<T> { yield a; }
func each<T>(T a, string x): generator<T> { yield a; yield a; }
func inside<U>(U a, any x): string { zoo.Animal r = make<U>(a, x); return "${typeof(r)}"; }
func atExit(any x): void { defer make<int>(1, x); io.println("body"); }
any n = 4;
any s = "q";
zoo.Animal first = make<int>(1, n);
zoo.Animal second = make<int>(1, s);
io.println("${typeof(first)}${typeof(second)}");
io.println(inside<string>("a", n));
atExit(s);
io.println(await later<int>(1, s));
for (x in each<int>(5, s)) { io.println("${x}"); }
`

	ev, vm := parityModuleOutputs(t, map[string]string{"zoo.gb": module}, source)

	const want = "int int\nstring int\nDogAnimal\nint string\nDog\nbody\nstring int\nlater string int\n5\n5\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
