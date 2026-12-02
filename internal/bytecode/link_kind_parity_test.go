package bytecode_test

import (
	"strings"
	"testing"
)

const linkKindDonor = `module lk_base;
export class SomeClass {}
export interface SomeInterface {
    func hi(): string { return "hi"; }
}
export type ClassAlias = SomeClass;
export type IfaceAlias = SomeInterface;
`

func TestParityCrossModuleLinkKindMismatch(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lk_base.gb": linkKindDonor})
	cases := []struct{ source, want string }{
		{"import lk_base;\nclass X implements lk_base.SomeClass {}\n", `"lk_base.SomeClass" is not an interface`},
		{"import lk_base as kb;\nclass X implements kb.SomeClass {}\n", `"kb.SomeClass" is not an interface`},
		{"import lk_base;\nclass Y extends lk_base.SomeInterface {}\n", `"lk_base.SomeInterface" is not a class`},
		{"import lk_base;\nclass X implements lk_base.ClassAlias {}\n", `"lk_base.ClassAlias" is not an interface`},
		{"from lk_base import IfaceAlias;\nclass Y extends IfaceAlias {}\n", `"IfaceAlias" is not a class`},
		{"from lk_base import SomeClass;\nclass X implements SomeClass {}\n", `"SomeClass" is not an interface`},
		{"import lk_base;\ntype Local = lk_base.SomeInterface;\nclass Y extends Local {}\n", `"Local" is not a class`},
	}
	for _, tc := range cases {
		_, _, evErr, vmErr := parityModulesDirWithErrors(t, dir, "import io;\n"+tc.source+"io.println(\"accepted\");\n")
		if evErr == nil || !strings.Contains(evErr.Error(), tc.want) {
			t.Fatalf("%q: evaluator error %v, want %q", tc.source, evErr, tc.want)
		}
		if vmErr == nil || !strings.Contains(vmErr.Error(), tc.want) {
			t.Fatalf("%q: vm error %v, want %q", tc.source, vmErr, tc.want)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lk_base as kb;
from lk_base import IfaceAlias;
class Ok extends kb.ClassAlias implements kb.SomeInterface {}
class Ok2 implements IfaceAlias {}
io.println(Ok().hi() + " " + Ok2().hi());
`)
	if ev != "hi hi\n" || vm != "hi hi\n" {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
}
