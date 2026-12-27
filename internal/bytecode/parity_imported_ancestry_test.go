package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeAncestryDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{
		"ancbase.gb": `module ancbase;
export interface Named { func name(): string; }
export class Animal implements Named { func name(): string { return "animal"; } }
export class Dog extends Animal { func name(): string { return "dog"; } }
export class Rock {}
export enum Colour implements Named { Red; func name(): string { return "colour"; } }
`,
		"ancleaf.gb": `module ancleaf;
import ancbase as b;
export class Puppy extends b.Dog { func name(): string { return "puppy"; } }
export class Animal { func name(): string { return "impostor"; } }
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const ancestryPrelude = `import io;
import ancbase;
import ancleaf;
func dog(): ancbase.Dog { return ancbase.Dog(); }
func puppy(): ancleaf.Puppy { return ancleaf.Puppy(); }
func red(): ancbase.Colour { return ancbase.Colour.Red; }
`

func TestParityImportedSubclassFitsImportedParent(t *testing.T) {
	dir := writeAncestryDonors(t)
	for name, tc := range map[string]struct{ body, want string }{
		"function":     {`func c(ancbase.Animal a): string { return a.name(); } io.println(c(dog())); io.println(c(a: puppy()));`, "dog\npuppy\n"},
		"interface":    {`func c(ancbase.Named a): string { return a.name(); } io.println(c(puppy())); io.println(c(red()));`, "puppy\ncolour\n"},
		"method":       {`class M { func c(ancbase.Animal a): string { return a.name(); } static func s(ancbase.Animal a): string { return a.name(); } } class N extends M {} io.println(N().c(dog())); io.println(N.s(puppy()));`, "dog\npuppy\n"},
		"constructor":  {`class M { ancbase.Animal a; func M(ancbase.Animal a) { this.a = a; } } class N extends M { func N(ancleaf.Puppy p) { parent(p); } } io.println(M(dog()).a.name()); io.println(N(puppy()).a.name());`, "dog\npuppy\n"},
		"default":      {`func c(ancbase.Animal a = puppy()): string { return a.name(); } io.println(c());`, "puppy\n"},
		"overload":     {`func c(ancbase.Animal a): int { return 1; } func c(int a): int { return 2; } io.println(c(puppy())); io.println(c(3));`, "1\n2\n"},
		"local parent": {`class L extends ancleaf.Puppy {} func l(): L { return L(); } func c(ancbase.Animal a): string { return a.name(); } io.println(c(l())); ancbase.Named n = l(); io.println(n.name());`, "puppy\npuppy\n"},
		"return pick":  {`class R {} func o(int n): R { return R(); } func o(int n): ancbase.Dog { return ancbase.Dog(); } ancbase.Animal p = o(1); io.println(p.name()); func m(int n): ancbase.Dog { return ancbase.Dog(); } func m(string s): ancleaf.Puppy { return ancleaf.Puppy(); } ancbase.Animal a = m(1); ancbase.Named b = m("x"); io.println(a.name()); io.println(b.name());`, "dog\ndog\npuppy\n"},
		"unknown pick": {`class L extends ancbase.Dog {} func f(int n): ancbase.Dog { return ancbase.Dog(); } func f(string s): L { return L(); } ancbase.Animal a = f(-1); ancbase.Animal b = f("x".trim()); io.println(typeof(a)); io.println(typeof(b));`, "Dog\nL\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputsModulesDir(t, dir, ancestryPrelude+tc.body)
			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}

func TestParityUnrelatedImportedObjectRefusedWhileRunning(t *testing.T) {
	dir := writeAncestryDonors(t)
	for name, tc := range map[string]struct{ body, want string }{
		"argument":         {`func c(ancbase.Animal a): string { return a.name(); } any r = ancbase.Rock(); try { io.println(c(r)); } catch (TypeError e) { io.println(e.message); }`, "c expects ancbase.Animal for parameter 'a', got Rock\n"},
		"same name":        {`func c(ancbase.Animal a): string { return a.name(); } any r = ancleaf.Animal(); try { io.println(c(r)); } catch (TypeError e) { io.println("refused"); }`, "refused\n"},
		"local declared":   {`class L implements ancbase.Named { func name(): string { return "l"; } } func l(): L { return L(); } try { ancbase.Animal a = l(); io.println("accepted"); } catch (TypeError e) { io.println(e.message); }`, "type error: cannot assign L to ancbase.Animal\n"},
		"local reassigned": {`class L extends ancbase.Dog {} func l(): L { return L(); } ancbase.Animal a = l(); any r = ancbase.Rock(); try { a = r; io.println("accepted"); } catch (TypeError e) { io.println(a.name()); }`, "dog\n"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputsModulesDir(t, dir, ancestryPrelude+tc.body)
			if ev != tc.want || vm != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
