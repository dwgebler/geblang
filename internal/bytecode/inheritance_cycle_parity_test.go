package bytecode_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// withinDeadline fails the test instead of hanging when fn does not return.
func withinDeadline(t *testing.T, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("did not return within 20s")
	}
}

// cycleMismatch runs source on both backends and describes any departure from failing with want before output.
func cycleMismatch(t *testing.T, modules map[string]string, source, want string) string {
	t.Helper()
	var problem string
	withinDeadline(t, func() {
		dir := writeParityModules(t, modules)
		ev, vm, evErr, vmErr := parityModulesDirWithErrors(t, dir, source)
		switch {
		case evErr == nil || !strings.Contains(evErr.Error(), want):
			problem = fmt.Sprintf("evaluator error %v, want %q", evErr, want)
		case vmErr == nil || !strings.Contains(vmErr.Error(), want):
			problem = fmt.Sprintf("vm error %v, want %q", vmErr, want)
		case ev != "" || vm != "":
			problem = fmt.Sprintf("a cycle must stop the module before it runs; evaluator %q, vm %q", ev, vm)
		}
	})
	return problem
}

func TestParityInheritanceCycleSameModule(t *testing.T) {
	cases := []struct{ source, want string }{
		{"import io;\nio.println(\"start\");\nclass A extends B { func a(): int { return 1; } }\nclass B extends A { func b(): int { return 2; } }\nio.println(A().b());\n", "inheritance cycle: A -> B -> A"},
		{"import io;\nio.println(\"start\");\nclass A extends A {}\n", "inheritance cycle: A -> A"},
		{"import io;\nio.println(\"start\");\nclass X extends A {}\nclass A extends B {}\nclass B extends C {}\nclass C extends A {}\nio.println(X());\n", "inheritance cycle: A -> B -> C -> A"},
		{"import io;\nio.println(\"start\");\ntype Base = B;\nclass A extends Base {}\nclass B extends A {}\n", "inheritance cycle: A -> B -> A"},
		{"import io;\nio.println(\"start\");\ninterface I extends J { func i(): int { return 1; } }\ninterface J extends I {}\nclass C implements I {}\nio.println(C().i());\n", "inheritance cycle: I -> J -> I"},
		{"import io;\nio.println(\"start\");\ninterface I extends I {}\n", "inheritance cycle: I -> I"},
		{"import io;\nio.println(\"start\");\ninterface K {}\ninterface I extends K, J {}\ninterface J extends I {}\n", "inheritance cycle: I -> J -> I"},
		{"import io;\nio.println(\"start\");\nclass Sub extends A {}\nclass A extends B {}\nclass B extends A {}\nio.println(Sub() instanceof A);\n", "inheritance cycle: A -> B -> A"},
	}
	for _, tc := range cases {
		if problem := cycleMismatch(t, map[string]string{}, tc.source, tc.want); problem != "" {
			t.Fatalf("%s\nsource:\n%s", problem, tc.source)
		}
	}
}

func TestParityInheritanceCycleInImportedModule(t *testing.T) {
	donor := map[string]string{"cycle_donor.gb": `module cycle_donor;
type Alias = B;
export class A extends Alias {
    func a(): int { return 1; }
}
export class B extends A {
    func b(): int { return 2; }
}
`}
	if problem := cycleMismatch(t, donor, "import io;\nimport cycle_donor;\nclass L extends cycle_donor.A {}\nio.println(L().b());\n", "inheritance cycle: A -> B -> A"); problem != "" {
		t.Fatal(problem)
	}
	ifaceDonor := map[string]string{"icycle_donor.gb": `module icycle_donor;
export interface I extends J {
    func i(): int { return 1; }
}
export interface J extends I {}
`}
	if problem := cycleMismatch(t, ifaceDonor, "import io;\nimport icycle_donor;\nclass C implements icycle_donor.I {}\nio.println(C().i());\n", "inheritance cycle: I -> J -> I"); problem != "" {
		t.Fatal(problem)
	}
}

func TestParityAcyclicHierarchiesStillLink(t *testing.T) {
	source := `import io;
class Root {
    func who(): string { return "root"; }
}
type Base = Root;
class Leaf extends Mid {}
class Mid extends Base {}
interface Top { func t(): string { return "top"; } }
interface Left extends Top {}
interface Right extends Top {}
interface Both extends Left, Right {}
class Impl implements Both {}
io.println(Leaf().who() + " " + Impl().t());
`
	ev, vm := parityOutputs(t, source)
	if want := "root top\n"; ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
