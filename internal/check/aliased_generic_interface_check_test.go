package check

import (
	"path/filepath"
	"testing"
)

func TestCheck_AliasedFromImportGenericInterfaceArguments(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "gcd.gb", "module gcd;\nexport interface Holder<T> { func get(): T; }\n")
	main := `from gcd import Holder as RH;
class AlH implements RH<string> { func AlH() {} func get(): string { return "s"; } }
func takesInt(RH<int> h): int { return 1; }
func takesStr(RH<string> h): int { return 1; }
RH<int> bad = AlH();
let n = takesInt(AlH());
RH<string> ok = AlH();
let m = takesStr(AlH());
`

	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))

	var errLines []int
	for _, d := range diags {
		if d.Severity == SeverityError {
			errLines = append(errLines, d.Line)
		}
	}
	if len(errLines) < 2 || errLines[0] != 5 || errLines[len(errLines)-1] != 6 {
		t.Fatalf("errors on lines %v, want lines 5 and 6 only; diagnostics %+v", errLines, diags)
	}
}
