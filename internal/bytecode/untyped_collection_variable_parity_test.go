package bytecode_test

import (
	"fmt"
	"testing"
)

func TestCollectionVariableWithoutElementTypes_RefusesOtherValues(t *testing.T) {
	const module = `module holder;
export type Rows = list;
export list rows = [];
export func setRows(any v): void { rows = v; }
export class Shelf { list items = []; func keep(any v): string { list held = v; return "${typeof(held)}"; } }
`
	const prelude = `import io;
import holder;
type Many = list;
type Maybe = ?list;
list shared = [];
class Box<T> { T v; func Box(T v) { this.v = v; } func hold(any x): string { T held = x; return "${typeof(held)}"; } }
`
	for name, body := range map[string]string{
		"declaration":           "list x = v; io.println(typeof(x));",
		"assignment":            "list x = [1]; x = v; io.println(typeof(x));",
		"nullable":              "?list x = v; io.println(typeof(x));",
		"union":                 "list|string x = v; io.println(typeof(x));",
		"alias":                 "Many x = v; io.println(typeof(x));",
		"nullable alias":        "Maybe x = v; io.println(typeof(x));",
		"imported alias":        "holder.Rows x = v; io.println(typeof(x));",
		"local in a function":   "func f(any p): void { list x = []; x = p; io.println(typeof(x)); } f(v);",
		"parameter written":     "func f(list x, any p): void { x = p; io.println(typeof(x)); } f([], v);",
		"module variable":       "func f(): void { shared = v; } f(); io.println(typeof(shared));",
		"captured variable":     "func f(any p): void { list x = []; let g = func(): void { x = p; }; g(); io.println(typeof(x)); } f(v);",
		"destructuring":         "list x = []; int y = 0; x, y = [v, 1]; io.println(typeof(x));",
		"loop variable":         "list<any> all = [v]; for (list x in all) { io.println(typeof(x)); }",
		"null coalescing":       "?list x = null; x ??= v; io.println(typeof(x));",
		"set by its module":     "holder.setRows(v); io.println(typeof(holder.rows));",
		"in an imported method": "io.println(holder.Shelf().keep(v));",
		"bound type parameter":  "io.println(Box<list>([]).hold(v));",
	} {
		t.Run(name, func(t *testing.T) {
			for value, accepted := range map[string]bool{"[1]": true, "5": false, "{\"a\": 1}": false, "holder.Shelf()": false} {
				source := fmt.Sprintf("%sany v = %s;\ntry { %s } catch (TypeError e) { io.println(\"refused\"); }\n", prelude, value, body)

				ev, vm := parityModuleOutputs(t, map[string]string{"holder.gb": module}, source)

				want := "refused\n"
				if accepted {
					want = "list\n"
				}
				if ev != want || vm != want {
					t.Fatalf("value %s: evaluator %q, vm %q, want %q", value, ev, vm, want)
				}
			}
		})
	}
}

func TestDictAndSetVariablesWithoutElementTypes_NameTheRefusedType(t *testing.T) {
	const source = `import io;
any n = 5;
any xs = [1];
dict d = {"a": 1};
set s = {1};
try { d = xs; } catch (Error e) { io.println(e.class + ": " + e.message); }
try { s = n; } catch (Error e) { io.println(e.class + ": " + e.message); }
try { list l = d as any; } catch (Error e) { io.println(e.class + ": " + e.message); }
io.println("${d.length()} ${s.length()}");
`

	ev, vm := parityOutputs(t, source)

	const want = "TypeError: type error: cannot assign list<int> to dict\nTypeError: type error: cannot assign int to set\nTypeError: type error: cannot assign dict<string,int> to list\n1 1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestArrayOfAny_RefusesValuesThatAreNotLists(t *testing.T) {
	const source = `import io;
class Field { any[] xs = []; static any[] ys = []; func set(any v): void { this.xs = v; } }
func take(any[] a): void {}
func give(any v): any[] { return v; }
func attempt(callable f): void { try { f(); io.println("ok"); } catch (Error e) { io.println(e.class + ": " + e.message); } }
any n = 5;
any l = [1, "a"];
attempt(func(): void { any[] x = n; });
attempt(func(): void { ?any[] x = n; });
attempt(func(): void { any[]|string x = n; });
attempt(func(): void { any[][] x = [5] as any; });
attempt(func(): void { take(n); });
attempt(func(): void { give(n); });
attempt(func(): void { Field().set(n); });
attempt(func(): void { Field.ys = n; });
attempt(func(): void { any[] x = l; take(l); give(l); Field().set(l); Field.ys = l; });
`

	ev, vm := parityOutputs(t, source)

	const want = `TypeError: type error: cannot assign int to any[]
TypeError: type error: cannot assign int to ?any[]
TypeError: type error: cannot assign int to any[] | string
TypeError: type error: cannot assign list to any[][] (element at index 0 is int)
TypeError: take expects any[] for parameter 'a', got int
TypeError: give expects any[] return, got int
TypeError: cannot assign int to any[] field Field.xs
TypeError: cannot assign int to any[] field Field.ys
ok
`
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
