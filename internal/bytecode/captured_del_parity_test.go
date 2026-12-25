package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestParityCapturedVariableUsableUntilTheClosureDeletesIt(t *testing.T) {
	src := "import io;\nclass R { int v = 5; func ~R() { io.println(\"gone\"); } }\nfunc a(): int { let r = R(); defer func(): void { del r; }(); io.println(\"work\"); return r.v; }\nfunc b(): void { let r = R(); let end = func(): void { del r; }; io.println(r.v); end(); }\nio.println(a());\nb();\n"
	eval, vm := parityOutputs(t, src)
	want := "work\ngone\n5\n5\ngone\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestCheckStillRejectsUseAfterDelInTheSameFunction(t *testing.T) {
	cases := map[string]string{
		"after del":            "func f(): int { let r = [1]; del r; return r.length(); }\n",
		"inside the closure":   "func f(): void { let r = [1]; let g = func(): int { del r; return r.length(); }; }\n",
		"closure written late": "func f(): void { let r = [1]; del r; let g = func(): int { return r.length(); }; }\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, diags := check.Source("main.gb", src, check.Options{})
			for _, d := range diags {
				if strings.Contains(d.Message, "use of destroyed binding") {
					return
				}
			}
			t.Fatalf("use after del not reported: %+v", diags)
		})
	}
}
