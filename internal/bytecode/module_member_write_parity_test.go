package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func compileNativeWrite(t *testing.T, source string) error {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	_, err := bytecode.CompileWithOptions(program, []byte(source), "test", bytecode.CompileOptions{NativeSymbols: evaluator.NativeModuleSymbols()})
	return err
}

func TestNativeModuleMemberWriteCompileErrors(t *testing.T) {
	cases := map[string]string{
		"import math;\nmath.nope = 1;\n":                              "line 2:6: math has no exported member nope",
		"import math;\nmath.nope += 1;\n":                             "line 2:6: math has no exported member nope",
		"import math as m;\nfunc f(): void { m.nope++; }\n":           "line 2:20: math has no exported member nope",
		"import math;\nclass C { func g(): void { --math.nope; } }\n": "line 2:35: math has no exported member nope",
		"import math;\nmath.pi = 3.0;\n":                              "line 2:1: 'math' is a module, not a value",
		"import math;\nlet f = func(): void { math.pi -= 1.0; };\n":   "line 2:24: 'math' is a module, not a value",
	}
	for source, want := range cases {
		err := compileNativeWrite(t, source)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: want %q, got %v", source, want, err)
		}
	}
}

func TestShadowedModuleNameWriteStillCompilesAndRuns(t *testing.T) {
	source := `import io;
import math;
func f(): string {
    let math = {"pi": 1};
    math["pi"] += 2;
    return "${math}";
}
io.println("${f()} ${math.abs(-2)}");
`
	if err := compileNativeWrite(t, source); err != nil {
		t.Fatalf("compile: %v", err)
	}
	ev, vm := parityOutputs(t, source)
	if ev != vm || strings.TrimSpace(ev) != `{"pi": 3} 2` {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}

func TestUnknownModuleMemberWriteAnalyzerMessage(t *testing.T) {
	cases := map[string]string{
		"import donor;\ndonor.nope = 1;\n":                  "donor has no exported member nope",
		"import donor as d;\nd.nope += 1;\n":                "donor has no exported member nope",
		"import donor;\nfunc f(): void { donor.nope--; }\n": "donor has no exported member nope",
		"import donor;\ndonor.count = 1;\n":                 "'donor' is a module, not a value",
	}
	for source, want := range cases {
		p := parser.New(lexer.New(source))
		program := p.ParseProgram()
		analyzer := semantic.New()
		analyzer.SetModuleMemberResolver(func(canonical, name string) (bool, bool) {
			return canonical == "donor" && name == "count", canonical == "donor"
		})
		var errs []string
		for _, d := range analyzer.Analyze(program) {
			if d.Severity == semantic.SeverityError {
				errs = append(errs, d.Message)
			}
		}
		if len(errs) != 1 || !strings.HasPrefix(errs[0], want) {
			t.Errorf("%q: want one %q error, got %v", source, want, errs)
		}
	}
}
