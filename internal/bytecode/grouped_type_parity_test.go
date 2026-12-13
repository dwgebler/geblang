package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const groupedTypeLib = `module fnalias;

export type IntFn = func(int): int;

export func take(IntFn | string op): string {
    return op instanceof string ? op : "fn";
}
`

const groupedTypeProgram = `import io;
import fnalias;

type IntFn = func(int): int;
type StrFn = func(string): string;

interface A { func a(): int; }
interface B { func b(): int; }
class AB implements A, B {
    func a(): int { return 1; }
    func b(): int { return 2; }
}

class Holder {
    IntFn | string value = "s";
    (func(string s): bool) | int check = 1;
}

func direct((func(int): int) | string op): string { return op instanceof string ? op : "fn"; }
func aliased(IntFn | string op): string { return op instanceof string ? op : "fn"; }
func pick(IntFn | StrFn f): string { return "ok"; }
func both((A & B) | string x): string { return "ok"; }

func attempt(func f, any arg): string {
    try {
        return f(arg);
    } catch (TypeError e) {
        return e.message;
    }
}

any bad = true;
io.println(direct("x"));
io.println(direct((int n) => n));
io.println(aliased("y"));
io.println(aliased((int n) => n));
io.println(attempt(aliased, bad));
io.println(pick((string s) => s));
io.println(attempt(pick, bad));
io.println(both(AB()));
io.println(fnalias.take("z"));
io.println(fnalias.take((int n) => n));
io.println(attempt(fnalias.take, bad));
int | string mixed = "m";
io.println(mixed);
IntFn | string local = (int n) => n * 3;
io.println(local instanceof string);
list<IntFn | int> xs = [1, (int n) => n];
io.println(xs.length());
try { any s = "s"; xs.push(s); } catch (TypeError e) { io.println(e.message); }
(func(int): int)[] fs = [(int n) => n + 1];
io.println(fs[0](1));
?(int | string)[] maybe = null;
io.println(maybe);
Holder h = Holder();
h.value = (int n) => n;
io.println(h.value instanceof string);
try { any n = 4; h.value = n; } catch (TypeError e) { io.println(e.message); }
any fn = (int n) => n;
io.println(fn instanceof (func(int): int) | string);
io.println(5 instanceof (func(int): int) | string);
`

const groupedTypeOutput = `x
fn
y
fn
aliased expects (func(int): int) | string for parameter 'op', got bool
ok
pick expects (func(int): int) | func(string): string for parameter 'f', got bool
ok
z
fn
take expects (func(int): int) | string for parameter 'op', got bool
m
false
2
cannot push string to list<(func(int): int) | int>
2
null
false
cannot assign int to (func(int): int) | string field Holder.value
true
false
`

func TestGroupedAndAliasedCallableUnionsParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fnalias.gb"), []byte(groupedTypeLib), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, groupedTypeProgram)

	// Assert
	if evOut != groupedTypeOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, groupedTypeOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
