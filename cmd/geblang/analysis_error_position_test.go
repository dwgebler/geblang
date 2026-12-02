package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunScriptAnalysisErrorsCarryPosition(t *testing.T) {
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(previous) }()
	donor := "module positioned_donor;\nclass C {\n    static int n = 1;\n}\nexport func f(): int {\n    C c = C();\n    return c.n;\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "positioned_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, source, want string
	}{
		{"entry", "import io;\nclass Config {\n    static int level = 1;\n}\nConfig c = Config();\nio.println(c.level);\n", "line 6:14: Config.level is a static field; read it as Config.level"},
		{"imported", "import io;\nimport positioned_donor;\nio.println(positioned_donor.f());\n", "module positioned_donor: line 7:14: C.n is a static field; read it as C.n"},
	}
	for _, tc := range cases {
		for _, mode := range []executionMode{executionAuto, executionVMStrict, executionEvaluatorOnly} {
			sourcePath := filepath.Join(dir, tc.name+".gb")
			source := []byte(tc.source)
			if err := os.WriteFile(sourcePath, source, 0o644); err != nil {
				t.Fatal(err)
			}
			program, err := parseOnly(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			code, err := runScript(sourcePath, nil, source, program, mode, nil, &out, nil)
			if code == 0 || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s mode %v: code %d err %v, want %q", tc.name, mode, code, err, tc.want)
			}
			if out.Len() != 0 {
				t.Fatalf("%s mode %v: program ran: %q", tc.name, mode, out.String())
			}
		}
	}
}
