package check

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const nullableArgsDonor = `module nadonor;
export class Shelf {
    func Shelf() {}
    func put(int v): int { return v; }
    func tag(any v): string { return "t"; }
    static func make(int v): int { return v; }
}
export class Crate<T> {
    func Crate() {}
    func put(T v): void {}
}
export class Sized {
    func Sized(int size) {}
}
export func pick(int v): int { return v; }
`

const nullableArgsPrefix = `import nadonor;
from nadonor import Shelf, Crate;
class Local {
    func Local() {}
    func put(int v): int { return v; }
    func anyOf(any v): int { return 1; }
    static func make(int v): int { return v; }
    func pair(int v): string { return "int"; }
    func pair(?string v): string { return "?string"; }
}
class Child extends Local {}
class RemoteChild extends nadonor.Shelf {}
class Box<T> {
    func Box() {}
    func put(T v): void {}
}
class Ctor { func Ctor(int v) {} }
func f(int v): int { return v; }
func g(any v): int { return 1; }
func k(int v): string { return "int"; }
func k(?int v): string { return "?int"; }
?int n = 3;
?string ns = "s";
`

func writeNullableArgsDonor(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nadonor.gb"), []byte(nullableArgsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSourceAcceptsNullableArgumentsInEveryCallContext(t *testing.T) {
	dir := writeNullableArgsDonor(t)
	cases := map[string]string{
		"function":                  `f(n); g(n);`,
		"function expected return":  `int r = f(n); int s = g(n);`,
		"function overload by null": `string s = k(n);`,
		"method":                    `Local().put(n);`,
		"method any parameter":      `Local().anyOf(n);`,
		"method expected return":    `int r = Local().put(n);`,
		"method overload by null":   `Local().pair(ns);`,
		"static method":             `Local.make(n);`,
		"named argument":            `Local().put(v: n);`,
		"inherited method":          `Child().put(n);`,
		"this receiver":             `class Inner extends Local { func run(?int x): int { return this.put(x); } }`,
		"constructor":               `Ctor(n);`,
		"generic constructor":       `class Held<T> { func Held(T v) {} } Held<int>(n);`,
		"generic receiver int":      `Box<int>().put(n);`,
		"generic receiver any":      `Box<any>().put(n);`,
		"generic receiver nullable": `Box<?int>().put(n);`,
		"imported method":           `nadonor.Shelf().put(n); Shelf().tag(n);`,
		"imported static method":    `nadonor.Shelf.make(n); Shelf.make(n);`,
		"imported named argument":   `Shelf().put(v: n);`,
		"imported inherited":        `RemoteChild().put(n);`,
		"imported generic receiver": `nadonor.Crate<int>().put(n); Crate<int>().put(n);`,
		"imported constructor":      `nadonor.Sized(n);`,
		"imported function":         `nadonor.pick(n);`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, diags := Source(filepath.Join(dir, "main.gb"), nullableArgsPrefix+body, classCheckOpts(dir))
			for _, d := range diags {
				if d.Severity == SeverityError {
					t.Fatalf("nullable argument rejected: %+v", diags)
				}
			}
		})
	}
}

func TestSourceStillRejectsNullableArgumentsOfTheWrongType(t *testing.T) {
	dir := writeNullableArgsDonor(t)
	cases := map[string]string{
		"method":                  `Local().put(ns);`,
		"static method":           `Local.make(ns);`,
		"named argument":          `Local().put(v: ns);`,
		"inherited method":        `Child().put(ns);`,
		"generic receiver":        `Box<int>().put(ns);`,
		"imported method":         `Shelf().put(ns);`,
		"imported inherited":      `RemoteChild().put(ns);`,
		"imported generic method": `Crate<int>().put(ns);`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, diags := Source(filepath.Join(dir, "main.gb"), nullableArgsPrefix+body, classCheckOpts(dir))
			if !hasDiag(diags, "semantic", ".put expects int for parameter 'v', got ?string") && !hasDiag(diags, "semantic", ".make expects int for parameter 'v', got ?string") {
				t.Fatalf("?string to int accepted or misreported: %+v", diags)
			}
		})
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), nullableArgsPrefix+`?list<string> ls = ["a"]; func h(list<int> v): void {} h(ls);`, classCheckOpts(dir))
	if !hasDiag(diags, "semantic", "no matching overload for h: got (?list<string>), expected (list<int>)") {
		t.Fatalf("nullable element mismatch accepted: %+v", diags)
	}
}

func TestSourceMethodMismatchMessageMatchesFunctionsForOneSignature(t *testing.T) {
	dir := t.TempDir()
	source := `class Stack {
    func Stack() {}
    func push(int item): void {}
    func both(int v): void {}
    func both(string v, int w): void {}
}
Stack().push("s");
Stack().push(item: "s");
Stack().both(true);
Stack().push(1, 2);
`
	_, diags := Source(filepath.Join(dir, "main.gb"), source, classCheckOpts(dir))
	want := []string{
		"Stack.push expects int for parameter 'item', got string @7:9",
		"Stack.push expects int for parameter 'item', got string @8:9",
		"no matching overload for Stack.both: got (bool) @9:9",
		"no matching overload for Stack.push: got (int, int) @10:9",
	}
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, fmt.Sprintf("%s @%d:%d", d.Message, d.Line, d.Column))
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSourceBindsNullableTypeParameterToOperatorTypes(t *testing.T) {
	dir := t.TempDir()
	prefix := `interface A { func a(): int; }
interface B { func b(): int; }
class AB implements A, B { func AB() {} func a(): int { return 1; } func b(): int { return 2; } }
class Box<T> {
    func Box() {}
    func one(?T v): void {}
    func either(?T | bool v): void {}
}
`
	for name, body := range map[string]string{
		"union null":          `func u(Box<int | string> b): void { b.one(null); b.either(null); }`,
		"union members":       `func u(Box<int | string> b): void { b.one(1); b.one("s"); b.either(2); b.either(true); }`,
		"intersection null":   `func i(Box<A & B> b): void { b.one(null); b.either(null); }`,
		"intersection member": `func i(Box<A & B> b): void { b.one(AB()); b.either(AB()); }`,
	} {
		t.Run(name, func(t *testing.T) {
			_, diags := Source(filepath.Join(dir, "main.gb"), prefix+body, classCheckOpts(dir))
			for _, d := range diags {
				if d.Severity == SeverityError {
					t.Fatalf("valid ?T argument rejected: %+v", diags)
				}
			}
		})
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), prefix+`func u(Box<int | string> b): void { b.one(true); b.either(1.5f); }`, classCheckOpts(dir))
	if !hasDiag(diags, "semantic", "Box.one expects ?int | ?string for parameter 'v', got bool") || !hasDiag(diags, "semantic", "Box.either expects ?int | ?string | bool for parameter 'v', got float") {
		t.Fatalf("union non-member accepted: %+v", diags)
	}
}
