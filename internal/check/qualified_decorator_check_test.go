package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/modules"
)

const qualifiedDecoratorDonor = `module aspects;

export func wrap(func f): func { return f; }
export func loose(any target): any { return target; }
export func route(string path): dict<string, any> { return {"path": path}; }
export class Marker {}
func hidden(any target): any { return target; }
`

func qualifiedDecoratorDiagnostics(t *testing.T, source string) []Diagnostic {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "aspects.gb"), []byte(qualifiedDecoratorDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, opts)
	return diags
}

func TestCheckWarnsOnQualifiedDecoratorNamingAFunction(t *testing.T) {
	source := `import aspects;
import aspects as asp;
import json;
@aspects.wrap
func top(): void {}
@asp.loose
class Svc {
    @aspects.wrap
    func Svc() {}
    @asp.loose
    func run(): void {
        @aspects.wrap
        func inner(): void {}
    }
    @aspects.loose
    static func make(): void {}
}
@json.stringify
func encoded(): void {}
`
	want := []string{
		"4:1:@aspects.wrap is metadata only and never calls aspects.wrap; use `from aspects import wrap` and @wrap to apply it",
		"6:1:@asp.loose is metadata only and never calls asp.loose; use `from aspects import loose` and @loose to apply it",
		"8:5:@aspects.wrap",
		"10:5:@asp.loose",
		"12:9:@aspects.wrap",
		"15:5:@aspects.loose",
		"18:1:@json.stringify is metadata only and never calls json.stringify; use `from json import stringify` and @stringify to apply it",
	}
	var got []string
	for _, d := range qualifiedDecoratorDiagnostics(t, source) {
		if d.Rule != "decorator" {
			continue
		}
		if d.Severity != SeverityWarning {
			t.Fatalf("expected a warning, got %+v", d)
		}
		got = append(got, strings.Join([]string{strconv.Itoa(d.Line), strconv.Itoa(d.Column), d.Message}, ":"))
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d decorator warnings, got %q", len(want), got)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Fatalf("warning %d: expected prefix %q, got %q", i, want[i], got[i])
		}
	}
}

func TestCheckQualifiedMetadataDecoratorsStayQuiet(t *testing.T) {
	source := `import aspects;
from aspects import wrap;
@aspects.route("/x")
func routed(): void {}
@aspects.Marker
class Marked {
    @aspects.loose
    int field = 0;
    @Assert.email
    string mail = "a@b.c";
    func take(@aspects.loose int n): void {}
}
@aspects.hidden
func hiddenTarget(): void {}
@Assert.notBlank
func bare(): void {}
@wrap
func applied(): void {}
`
	for _, d := range qualifiedDecoratorDiagnostics(t, source) {
		if d.Rule == "decorator" {
			t.Fatalf("unexpected decorator warning: %+v", d)
		}
	}
	shadowed := "import aspects;\nfunc run(): void {\n    let aspects = 1;\n}\n@aspects.wrap\nfunc top(): void {}\n"
	for _, d := range qualifiedDecoratorDiagnostics(t, shadowed) {
		if d.Rule == "decorator" {
			t.Fatalf("unexpected decorator warning with a shadowing local: %+v", d)
		}
	}
}
