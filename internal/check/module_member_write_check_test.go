package check

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/modules"
)

func TestCheckReportsUnknownModuleMemberWritesLikeReads(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "donor.gb", "module donor;\nexport let count = 0;\nexport func bump(): void { count += 1; }\n")
	main := `import math;
import donor;
import donor as d;
let r = donor.nope;
donor.nope = 1;
donor.nope += 1;
d.nope++;
--math.nope;
math.nope *= 2;
math.nope = 3;
func f(): void { donor.nope -= 1; }
class K { func m(): void { d.nope ??= 1; } }
let g = func(): void { math.nope++; };
`
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true, NativeSymbols: evaluator.NativeModuleSymbols()}
	_, diags := Source(filepath.Join(dir, "main.gb"), main, opts)
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, d.String())
		}
	}
	want := []string{
		`4:15: error[import]: donor has no exported member nope`,
		`5:7: error[import]: donor has no exported member nope`,
		`6:7: error[import]: donor has no exported member nope`,
		`7:3: error[import]: donor has no exported member nope`,
		`8:8: error[import]: math has no exported member nope`,
		`9:6: error[import]: math has no exported member nope`,
		`10:6: error[import]: math has no exported member nope`,
		`11:24: error[import]: donor has no exported member nope`,
		`12:30: error[import]: donor has no exported member nope`,
		`13:29: error[import]: math has no exported member nope`,
	}
	joined := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("missing diagnostic %q in:\n%s", w, joined)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d errors, want %d:\n%s", len(got), len(want), joined)
	}
}

func TestCheckKeepsModuleValueErrorForKnownMemberWrites(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "donor.gb", "module donor;\nexport let count = 0;\n")
	main := "import math;\nimport donor;\ndonor.count = 1;\ndonor.count += 1;\nmath.pi = 3.0;\n"
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true, NativeSymbols: evaluator.NativeModuleSymbols()}
	_, diags := Source(filepath.Join(dir, "main.gb"), main, opts)
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, d.String())
		}
	}
	want := []string{
		`3:1: error[semantic]: 'donor' is a module, not a value`,
		`4:1: error[semantic]: 'donor' is a module, not a value`,
		`5:1: error[semantic]: 'math' is a module, not a value`,
	}
	joined := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("missing diagnostic %q in:\n%s", w, joined)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d errors, want %d:\n%s", len(got), len(want), joined)
	}
}
