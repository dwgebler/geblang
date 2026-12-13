package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const reflectSignatureLib = `module sigreflect;

export type Pred = func(string text): bool;

export class Box<T> {
    func(T item, int n): T map = (T item, int n) => item;
    func each(func(T item): void action): ?func(T): bool { return null; }
}

export func filterWith(Pred p, list<func(int): int> fs): Pred { return p; }
`

const reflectSignatureProgram = `import io;
import reflect;
import sigreflect;

type IntFn = func(int x): int;

interface Runner {
    func run(func(int x): int f): func(int): bool;
}

class Hooks<T> {
    func(T item): T map = (T item) => item;
    ?func(int a, string b): void cb = null;
    func on(func(int x, string s): bool pred): func(): void { return () => null; }
    static func make(dict<string, function(): int> m): ?callable(string s): int { return null; }
}

class Named extends Hooks<string> {}

func takes(IntFn f, function(string s): bool g): IntFn { return f; }

func types(any params): list<any> {
    list<any> out = [];
    for (p in params) {
        out.push(p["type"]);
    }
    return out;
}

io.println(types(reflect.parameters(takes)));
io.println(reflect.returnType(takes));
io.println(types(reflect.fields(Hooks)));
io.println(types(reflect.fields(Named, inherited: true)));
io.println(types(reflect.parameters(reflect.method(Hooks, "on"))));
io.println(reflect.returnType(reflect.method(Hooks, "on")));
io.println(types(reflect.parameters(Hooks.make)));
io.println(reflect.returnType(Hooks.make));
io.println(reflect.interfaceMethods(Runner)[0]["returnType"]);
io.println(types(reflect.interfaceMethods(Runner)[0]["parameters"]));
io.println(types(reflect.parameters(sigreflect.filterWith)));
io.println(reflect.returnType(sigreflect.filterWith));
io.println(types(reflect.fields(sigreflect.Box)));
io.println(types(reflect.parameters(reflect.method(sigreflect.Box, "each"))));
io.println(reflect.returnType(reflect.method(sigreflect.Box, "each")));
`

const reflectSignatureOutput = `["func(int): int", "func(string): bool"]
func(int): int
["?func(int, string): void", "func(T): T"]
["?func(int, string): void", "func(T): T"]
["func(int, string): bool"]
func(): void
["dict<string, func(): int>"]
?func(string): int
func(int): bool
["func(int): int"]
["func(string): bool", "list<func(int): int>"]
func(string): bool
["func(T, int): T"]
["func(T): void"]
?func(T): bool
`

func TestReflectionRendersSignatureTypesCanonicallyParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sigreflect.gb"), []byte(reflectSignatureLib), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, reflectSignatureProgram)

	// Assert
	if evOut != reflectSignatureOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, reflectSignatureOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
