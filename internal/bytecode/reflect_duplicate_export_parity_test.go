package bytecode_test

import "testing"

func TestParityReflectBareNameDuplicateExportsPickFirstModuleAlphabetically(t *testing.T) {
	modules := map[string]string{
		"rdezeta.gb": `module rdezeta;
export func shared(): string { return "zeta"; }
export class Dup { func who(): string { return "zeta"; } }
`,
		"rdealpha.gb": `module rdealpha;
export func shared(): string { return "alpha"; }
export class Dup { func who(): string { return "alpha"; } }
`,
		"rdemid.gb": `module rdemid;
import reflect;
export func probe(): string {
    return reflect.function("shared")() + "/" + reflect.class("Dup")().who();
}
`,
	}
	main := `import io;
import reflect;
import rdealpha;
import rdemid;
import rdezeta;
io.println([reflect.function("shared")(), reflect.class("Dup")().who(), rdemid.probe(), reflect.function("shared") == rdealpha.shared]);
`
	want := "[\"alpha\", \"alpha\", \"alpha/alpha\", true]\n"
	// Map iteration order varies per run, so repeat to catch an order-dependent pick.
	for i := 0; i < 20; i++ {
		ev, vm := parityModuleOutputs(t, modules, main)
		if ev != want || vm != want {
			t.Fatalf("run %d: evaluator %q, vm %q, want %q", i, ev, vm, want)
		}
	}
}
