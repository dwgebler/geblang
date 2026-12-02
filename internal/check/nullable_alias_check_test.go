package check

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func TestNullableUnionAliasAcceptsNull(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "nums.gb", "module nums;\nexport type Num = int | float;\nexport type MaybeNum = ?Num;\n")
	main := `import nums;
from nums import MaybeNum;
type Local = int | float;
type MaybeLocal = ?Local;
type Chain = MaybeLocal;
type Imported = ?nums.Num;
func a(MaybeLocal x): Chain { return null; }
func b(): Chain { return; }
func c(nums.MaybeNum x): MaybeNum { return x; }
MaybeLocal v = null;
Chain w = null;
Imported i = null;
MaybeNum m = null;
a(null);
c(null);
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true})
	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Fatalf("null rejected for a nullable union alias: %+v", d)
		}
	}
}

func TestNullableUnionAliasRejectsOtherTypes(t *testing.T) {
	dir := t.TempDir()
	main := `type Local = int | float;
type MaybeLocal = ?Local;
func a(MaybeLocal x): MaybeLocal { return "s"; }
MaybeLocal v = "s";
a("s");
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, Options{})
	var messages []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			messages = append(messages, d.Message)
		}
	}
	joined := strings.Join(messages, "\n")
	for _, want := range []string{"cannot return string from a returning MaybeLocal", "cannot assign string to MaybeLocal v", "a expects ?int | ?float for parameter 'x', got string"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
}
