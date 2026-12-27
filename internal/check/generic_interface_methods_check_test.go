package check

import (
	"strings"
	"testing"
)

func TestCheck_GenericInterfaceMethodsWithTheImplementersTypes(t *testing.T) {
	cases := []struct{ name, source, refused string }{
		{"written type", `class A implements Holds<int> { func put(int v): void { } func all(list<int> v): ?int { return null; } }`, ""},
		{"class of the parameter's name", `class A implements Same<Item> { func put(Item v): void { } }`, ""},
		{"alias", `class A implements Holds<Num> { func put(Num v): void { } func all(list<Num> v): ?Num { return null; } }`, ""},
		{"alias in a function type", `class A implements Calls<Num> { func put(func(Num): Num v): void { } }`, ""},
		{"renamed parameter", `class A<Z> implements Holds<Z> { func put(Z v): void { } func all(list<Z> v): ?Z { return null; } }`, ""},
		{"interface between", `class A implements Narrower<int> { func put(int v): void { } func all(list<int> v): ?int { return null; } }`, ""},
		{"inherited method", `class B { func put(int v): void { } func all(list<int> v): ?int { return null; } } class A extends B implements Holds<int> { }`, ""},
		{"enum", `enum A implements Holds<int> { On; func put(int v): void { } func all(list<int> v): ?int { return null; } }`, ""},
		{"list of the class's parameter", `class A<K> implements Holds<list<K>> { func put(list<K> v): void { } func all(list<list<K>> v): ?list<K> { return null; } }`, ""},
		{"list of a parameter with the interface's name", `class A<T> implements Holds<list<T>> { func put(list<T> v): void { } func all(list<list<T>> v): ?list<T> { return null; } }`, ""},
		{"dict of the class's parameter", `class A<K> implements Holds<dict<string, K>> { func put(dict<string, K> v): void { } func all(list<dict<string, K>> v): ?dict<string, K> { return null; } }`, ""},
		{"nullable parameter", `class A<K> implements Holds<?K> { func put(?K v): void { } func all(list<?K> v): ?K { return null; } }`, ""},
		{"list given twice", `class A<K> implements Listed<K> { func put(list<K> v): void { } func all(list<list<K>> v): ?list<K> { return null; } }`, ""},
		{"method of a generic parent", `class B<Z> { func put(Z v): void { } func all(list<Z> v): ?Z { return null; } } class A<K> extends B<list<K>> implements Holds<list<K>> { }`, ""},
		{"only a return type", `class A implements Gives<int> { func get(): string { return ""; } }`, ""},
		{"another return type", `class A implements Full<int> { func put(int v): void { } func get(): string { return ""; } }`, "method A.get returns string but overrides Full.get, which returns int"},
		{"any for the return type", `class A implements Full<int> { func put(int v): void { } func get(): any { return ""; } }`, "method A.get returns any but overrides Full.get, which returns int"},
		{"list of another return type", `class A implements Full<list<int>> { func put(list<int> v): void { } func get(): list<string> { return []; } }`, "method A.get returns list<string> but overrides Full.get, which returns list<int>"},
		{"another return type through an interface", `class A implements Longer<int> { func put(int v): void { } func get(): string { return ""; } }`, "method A.get returns string but overrides Full.get, which returns int"},
		{"another return type inherited", `class B { func put(int v): void { } func get(): string { return ""; } } class A extends B implements Full<int> { }`, "method A.get returns string but overrides Full.get, which returns int"},
		{"another return type in a subclass", `class B implements Full<int> { func put(int v): void { } func get(): int { return 1; } } class A extends B { func get(): string { return ""; } }`, "method A.get returns string but overrides B.get, which returns int"},
		{"another return type in an enum", `enum A implements Full<int> { On; func put(int v): void { } func get(): string { return ""; } }`, "method A.get returns string but overrides Full.get, which returns int"},
		{"another type", `class A implements Holds<int> { func put(string v): void { } func all(list<int> v): ?int { return null; } }`, "missing compatible method put(T)"},
		{"another element type", `class A implements Holds<int> { func put(int v): void { } func all(list<string> v): ?int { return null; } }`, "missing compatible method all(list<T>)"},
		{"another class", `class A implements Same<Other> { func put(Item v): void { } }`, "missing compatible method put(Item)"},
		{"enum with another type", `enum A implements Holds<int> { On; func put(string v): void { } func all(list<int> v): ?int { return null; } }`, "missing compatible method put(T)"},
	}
	const declarations = `type Num = int;
class Item { }
class Other { }
interface Holds<T> { func put(T v): void; func all(list<T> v): ?T; }
interface Narrower<E> extends Holds<E> { }
interface Same<Item> { func put(Item v): void; }
interface Listed<E> extends Holds<list<E>> { }
interface Gives<T> { func get(): T; }
interface Full<T> { func put(T v): void; func get(): T; }
interface Longer<E> extends Full<E> { }
interface Calls<T> { func put(func(T): T v): void; }
`
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()

			_, diags := Source(dir+"/main.gb", declarations+tc.source+"\n", classCheckOpts(dir))

			var errors []string
			for _, d := range diags {
				if d.Severity == SeverityError {
					errors = append(errors, d.Message)
				}
			}
			if tc.refused == "" && len(errors) > 0 {
				t.Fatalf("refused: %v", errors)
			}
			if tc.refused != "" && (len(errors) != 1 || !strings.Contains(errors[0], tc.refused)) {
				t.Fatalf("errors %v, want one about %s", errors, tc.refused)
			}
		})
	}
}
