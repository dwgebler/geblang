package bytecode_test

import "testing"

func TestParentCall_NoOverloadDecidedBelowAnImportedAncestor_RunsTheAncestor(t *testing.T) {
	const module = `module older;
export class Old { func k(int a): string { return "old"; } }
`
	const source = `import io;
import older;
class Mid extends older.Old { func k(float a, int b = 2): string { return "b"; } func k(float a, float c = 1.0f): string { return "c"; } }
class Low extends Mid { func up(int n): string { return parent.k(n); } func tie(): string { return parent.k(1.0f); } }
io.println(Low().up(1));
try { io.println(Low().tie()); } catch (Error e) { io.println(e.message); }
`

	ev, vm := parityModuleOutputs(t, map[string]string{"older.gb": module}, source)

	const want = "old\nambiguous overload for Mid.k\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
