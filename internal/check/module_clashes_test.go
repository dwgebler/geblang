package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestModuleClashes_ReportsTheSecondImportOfANameOnce(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"codec.gb":     "module codec;\n",
		"loud.gb":      "module loud;\nimport sub.user;\nimport codec;\nfunc again(): void { import codec; }\n",
		"lazy.gb":      "module lazy;\nimport sub.user;\nfunc f(): void { import codec; }\n",
		"calm.gb":      "module calm;\nimport sub.user;\nimport sub.codec;\n",
		"sub/codec.gb": "module sub.codec;\n",
		"sub/user.gb":  "module sub.user;\nimport codec;\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		file       string
		loadedOnly bool
		line       int
	}{{"loud.gb", false, 3}, {"loud.gb", true, 3}, {"lazy.gb", false, 3}, {"lazy.gb", true, 0}, {"calm.gb", false, 0}} {
		file := filepath.Join(root, tc.file)
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		program := parser.New(lexer.New(string(source))).ParseProgram()

		diags := ModuleClashes(file, program, Options{Resolver: NewDefaultResolver(file)}, tc.loadedOnly)

		if tc.line == 0 {
			if len(diags) != 0 {
				t.Errorf("%s (loaded only %v): unexpected %v", tc.file, tc.loadedOnly, diags)
			}
			continue
		}
		if len(diags) != 1 || diags[0].Line != tc.line || diags[0].File != file || diags[0].Severity != SeverityError || !strings.Contains(diags[0].Message, filepath.Join(root, "sub", "codec.gb")) {
			t.Errorf("%s (loaded only %v): got %v, want one error on line %d", tc.file, tc.loadedOnly, diags, tc.line)
		}
	}
}
