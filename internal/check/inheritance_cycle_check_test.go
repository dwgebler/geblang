package check

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func checkWithinDeadline(t *testing.T, file, src string, opts Options) []Diagnostic {
	t.Helper()
	result := make(chan []Diagnostic, 1)
	go func() {
		_, diags := Source(file, src, opts)
		result <- diags
	}()
	select {
	case diags := <-result:
		return diags
	case <-time.After(20 * time.Second):
		t.Fatalf("check did not return within 20s for %q", src)
		return nil
	}
}

const cycleUsage = `
@deprecated("old")
class Old {}
interface Named { func name(): string; }
class Impl implements Named {
    @override
    func name(): string { return "impl"; }
}
any v = A();
if (v instanceof B) {
    v.b();
}
A a = A();
a.a();
a.b();
a.missing();
let x = A(1);
`

func TestCheckReportsInheritanceCycles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	cases := map[string]string{
		"class A extends B { func a(): int { return 1; } }\nclass B extends A { func b(): int { return 2; } }\n" + cycleUsage:                                            "inheritance cycle: A -> B -> A",
		"class A extends A { func a(): int { return 1; } func b(): int { return 2; } }\nclass B extends A {}\n" + cycleUsage:                                             "inheritance cycle: A -> A",
		"type Alias = B;\nclass A extends Alias { func a(): int { return 1; } }\nclass B extends C { func b(): int { return 2; } }\nclass C extends A {}\n" + cycleUsage: "inheritance cycle: A -> B -> C -> A",
		"interface I extends J { func i(): int { return 1; } }\ninterface J extends I {}\nclass C implements I {}\nC().i();\nC().nope();\n":                              "inheritance cycle: I -> J -> I",
		"interface K {}\ninterface I extends K, J {}\ninterface J extends I {}\nclass C implements J {}\nany c = C();\nlet ok = c instanceof K;\n":                       "inheritance cycle: I -> J -> I",
	}
	for src, want := range cases {
		diags := checkWithinDeadline(t, file, src, classCheckOpts(dir))
		if !diagnosticsMention(diags, want) {
			t.Fatalf("%q: expected %q, got %v", src, want, diags)
		}
	}
}

func TestCheckImportingCyclicModuleReturns(t *testing.T) {
	dir := t.TempDir()
	donor := "module cycdonor;\n\nexport class A extends B {\n    func a(): int { return 1; }\n}\n\nexport class B extends A {\n    func b(): int { return 2; }\n}\n\nexport interface I extends J {}\nexport interface J extends I {}\n"
	if err := os.WriteFile(filepath.Join(dir, "cycdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	diags := checkWithinDeadline(t, filepath.Join(dir, "cycdonor.gb"), donor, classCheckOpts(dir))
	if !diagnosticsMention(diags, "inheritance cycle: A -> B -> A") || !diagnosticsMention(diags, "inheritance cycle: I -> J -> I") {
		t.Fatalf("donor cycles not reported: %v", diags)
	}
	main := "import cycdonor;\nclass L extends cycdonor.A implements cycdonor.I {}\nL l = L();\nl.a();\nl.b();\nl.nope();\nany v = l;\nlet ok = v instanceof cycdonor.B;\n"
	checkWithinDeadline(t, filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
}
