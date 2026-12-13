package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const mismatchLib = `module sigmod;

export func label(string s): int { return s.length(); }
export func gen<T>(T x): string { return "g"; }
export class Box { func size(string s): int { return 1; } }
`

const mismatchProgram = `import io;
import sigmod;

type IntFn = func(int): int;

class Holder {
    IntFn f = (int n) => n;
    func Holder(IntFn g = (int n) => n) { this.f = g; }
    func take(IntFn g): int { return g(1); }
}
class SubHolder extends Holder {}

func apply(IntFn f): int { return f(1); }
func ret(any v): IntFn { return v; }
func label(string s): int { return s.length(); }
func vf(int ... rest): string { return "v"; }
func gen<T>(T x): string { return "g"; }

func wrap(func(): int fn): func(): int { return fn; }
class K {
    @wrap
    func f(): int { return 1; }
    @wrap
    static func s(): int { return 2; }
}

func attempt(func f): void {
    try { f(); } catch (TypeError e) { io.println(e.message); }
}

any bad = label;
any pair = (string s, int n) => s;
any variadic = vf;
any generic = gen;
any imported = sigmod.label;
any importedGeneric = sigmod.gen;
any bound = sigmod.Box().size;
attempt(() => apply(bad));
attempt(() => apply(pair));
attempt(() => apply(variadic));
attempt(() => apply(generic));
attempt(() => apply(imported));
attempt(() => apply(importedGeneric));
attempt(() => apply(bound));
attempt(() => Holder(bad));
attempt(() => SubHolder().take(bad));
attempt(() => ret(bad));
attempt(() => { SubHolder h = SubHolder(); h.f = bad; });
attempt(() => { IntFn v = (int n) => n; v = bad; });
attempt(() => { list<IntFn> xs = []; xs.push(bad); });
attempt(() => { list<IntFn> xs = [(int n) => n]; xs[0] = bad; });
attempt(() => { dict<string, IntFn> d = {}; d["a"] = bad; });
attempt(() => { list<IntFn> xs = [bad]; });
attempt(() => { io.println(bad as IntFn); });
attempt(() => { io.println(5 as IntFn); });
attempt(() => { io.println([pair] as list<IntFn>); });
io.println(K().f() + K.s());
`

const mismatchOutput = `apply expects func(int): int for parameter 'f', got func(string): int
apply expects func(int): int for parameter 'f', got func(string, int)
apply expects func(int): int for parameter 'f', got func(int...): string
apply expects func(int): int for parameter 'f', got func(T): string
apply expects func(int): int for parameter 'f', got func(string): int
apply expects func(int): int for parameter 'f', got func(T): string
apply expects func(int): int for parameter 'f', got func(string): int
Holder expects func(int): int for parameter 'g', got func(string): int
Holder.take expects func(int): int for parameter 'g', got func(string): int
ret expects func(int): int return, got func(string): int
cannot assign func(string): int to func(int): int field SubHolder.f
type error: cannot assign func(string): int to func(int): int
cannot push func(string): int to list<func(int): int>
cannot assign func(string): int to list<func(int): int>
cannot assign func(string): int to dict<string, func(int): int>
type error: cannot assign list to list<func(int): int> (element at index 0 is func(string): int)
cannot cast func(string): int to func(int): int
cannot cast int to func(int): int
cannot cast list to list<func(int): int>: [0] is func(string, int), not func(int): int
3
`

func TestCallableMismatchMessagesNameTheSignatureParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sigmod.gb"), []byte(mismatchLib), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, mismatchProgram)

	// Assert
	if evOut != mismatchOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, mismatchOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
