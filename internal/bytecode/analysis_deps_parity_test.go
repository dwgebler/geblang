package bytecode_test

import (
	"reflect"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestEncodeDecodeAnalysisDeps(t *testing.T) {
	source := "let a = 1;\n"
	program := parser.New(lexer.New(source)).ParseProgram()
	chunk, err := bytecode.Compile(program, []byte(source), "parity")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	chunk.AnalysisDeps = []bytecode.AnalysisDep{
		{Module: "b", Path: "/p/b.gb", Hash: [32]byte{1, 2}},
		{Module: "pkg.c", Dirs: []string{"/p/pkg", "/p"}, Path: "/p/pkg/c.gb", Hash: [32]byte{3}},
	}
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reflect.DeepEqual(decoded.AnalysisDeps, chunk.AnalysisDeps) {
		t.Fatalf("analysis deps round trip: got %+v want %+v", decoded.AnalysisDeps, chunk.AnalysisDeps)
	}
}

// Both backends observe an imported module's current hierarchy after it changes.
func TestParityAfterDependencyChange(t *testing.T) {
	dir := t.TempDir()
	source := "import io;\nimport mid;\nio.println(mid.Child().m(2));\nio.println(mid.twice(3));\n"
	writeFile(t, dir, "mid.gb", "module mid;\nimport base;\nexport class Child extends base.Base {}\nexport func twice(int x): int { return base.scale(x) * 2; }\n")
	writeFile(t, dir, "base.gb", "module base;\nexport class Base {\n    func m(int x): int { return x + 1; }\n}\nexport func scale(int x): int { return x; }\n")
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != "3\n6\n" || ev != vm {
		t.Fatalf("before change: evaluator %q vm %q", ev, vm)
	}
	writeFile(t, dir, "base.gb", "module base;\nexport class Base {\n    func m(int x): int { return x * 10; }\n}\nexport func scale(int x): int { return x * 5; }\n")
	ev, vm = parityOutputsModulesDir(t, dir, source)
	if ev != "20\n30\n" || ev != vm {
		t.Fatalf("after change: evaluator %q vm %q", ev, vm)
	}
}
