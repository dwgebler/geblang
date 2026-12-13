package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const precedenceLib = `module precmod;

export interface A { func a(): int; }
export interface B { func b(): int; }

export func take(A & B | int x): string { return "ok"; }

export type Mixed = A & B | int;
`

const precedenceProgram = `import io;
import precmod;

interface A { func a(): int; }
interface B { func b(): int; }
class OnlyA implements A { func a(): int { return 1; } }
class AB implements A, B {
    func a(): int { return 1; }
    func b(): int { return 2; }
}
class SubAB extends AB {}

type Mixed = A & B | int;

class Holder { Mixed v = 0; }
class SubHolder extends Holder {}

func param(A & B | int x): string { return "ok"; }
func ret(any x): A & B | int { return x; }

func attempt(func f, any arg): string {
    try {
        return "${f(arg)}";
    } catch (TypeError e) {
        return e.message;
    }
}

any five = 5;
any onlyA = OnlyA();
io.println(attempt(param, five));
io.println(attempt(param, SubAB()));
io.println(attempt(param, onlyA));
io.println(attempt(ret, five));
io.println(attempt(ret, onlyA));
SubHolder h = SubHolder();
h.v = 7;
try { h.v = onlyA; } catch (TypeError e) { io.println(e.message); }
Mixed m = 3;
io.println(m);
io.println(5 instanceof A & B | int);
io.println(onlyA instanceof A & B | int);
io.println(match (five) { case Mixed x => "mixed"; default => "other"; });
io.println(match (onlyA) { case Mixed x => "mixed"; default => "other"; });
list<A & B | int> xs = [1, AB()];
try { xs.push(onlyA); } catch (TypeError e) { io.println(e.message); }
io.println(precmod.take(5));
io.println(attempt(precmod.take, onlyA));
precmod.Mixed pm = 9;
io.println(pm);
?Mixed nm = null;
io.println(nm);
`

const precedenceOutput = `ok
ok
param expects A & B | int for parameter 'x', got OnlyA
5
ret expects A & B | int return, got OnlyA
cannot assign OnlyA to A & B | int field SubHolder.v
3
true
false
mixed
other
cannot push OnlyA to list<A & B | int>
ok
take expects A & B | int for parameter 'x', got OnlyA
9
null
`

func TestIntersectionBindsTighterThanUnionParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "precmod.gb"), []byte(precedenceLib), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, precedenceProgram)

	// Assert
	if evOut != precedenceOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, precedenceOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
