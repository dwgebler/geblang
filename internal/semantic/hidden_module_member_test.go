package semantic_test

import (
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func analyzeWithModuleMembers(t *testing.T, source string) []semantic.Diagnostic {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	members := map[string]map[string]bool{
		"json":   {"parse": true, "stringify": true},
		"errors": {"new": true},
	}
	analyzer := semantic.New()
	analyzer.SetModuleMemberResolver(func(canonical, name string) (bool, bool) {
		known, ok := members[canonical]
		return known[name], ok
	})
	return analyzer.Analyze(program)
}

func TestAnalyzer_UntypedLocalHidingImportedModuleUsedAsModule_Warns(t *testing.T) {
	cases := map[string]string{
		"any parameter": `import json;
func f(any json): any { return json.stringify([1]); }`,
		"any local in closure": `import json;
let f = func(): any {
    any json = 1;
    return json.parse("[1]");
};`,
		"aliased import": `import errors as errs;
func f(any errs): any { return errs.new("x"); }`,
	}
	for name, source := range cases {
		diags := analyzeWithModuleMembers(t, source+"\n")

		if len(diags) != 1 || diags[0].Severity != semantic.SeverityWarning {
			t.Errorf("%s: got %v, want one warning", name, diags)
		}
	}
}

func TestAnalyzer_HidingLocalNotUsedAsModule_IsNotReported(t *testing.T) {
	for name, source := range map[string]string{
		"declaration only":         "import json;\nfunc f(list<int> json): int { return json.length(); }",
		"member not in module":     "import json;\nfunc f(any json): any { return json.items; }",
		"module not imported":      "func f(any json): any { return json.parse(\"[1]\"); }",
		"initializer reads module": "import json;\nfunc f(): any {\n    let json = json.parse(\"[1]\");\n    return json;\n}",
		"module used directly":     "import json;\nlet text = json.stringify([1]);",
	} {
		diags := analyzeWithModuleMembers(t, source+"\n")

		if len(diags) != 0 {
			t.Errorf("%s: got %v, want no diagnostics", name, diags)
		}
	}
}
