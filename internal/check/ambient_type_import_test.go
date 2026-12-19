package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

const ambientShadowDonor = `export class Request {
    func routePath(): string {
        return "own";
    }
}
`

func ambientShadowDiagnostics(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shadow.gb"), []byte(ambientShadowDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.gb")
	program := parser.New(lexer.New(src)).ParseProgram()
	var out []string
	for _, d := range CrossModuleAnalysis(path, program, Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}) {
		out = append(out, d.Message)
	}
	return out
}

func TestCrossModule_BareBuiltinTypeIgnoresAnImportedClassOfThatName(t *testing.T) {
	src := "import shadow as s;\nimport http;\n\nexport func handle(Request r): Response {\n    r.routePath = \"/x\";\n    let secure = r.isSecure();\n    return http.response(\"${secure}\");\n}\n"

	diags := ambientShadowDiagnostics(t, src)

	if len(diags) != 0 {
		t.Fatalf("bare Request resolved to the imported class: %v", diags)
	}
}

func TestCrossModule_ImportedClassNamedLikeABuiltinIsStillChecked(t *testing.T) {
	qualified := "import shadow as s;\n\nexport func f(s.Request r): void {\n    r.routePath = \"/x\";\n}\n"
	fromImported := "from shadow import Request;\n\nexport func f(Request r): void {\n    r.routePath = \"/x\";\n}\n"

	viaAlias := ambientShadowDiagnostics(t, qualified)
	viaFrom := ambientShadowDiagnostics(t, fromImported)

	for name, diags := range map[string][]string{"qualified": viaAlias, "from-import": viaFrom} {
		if len(diags) != 1 || !strings.Contains(diags[0], "routePath is a method and cannot be assigned") {
			t.Errorf("%s: %v", name, diags)
		}
	}
}
