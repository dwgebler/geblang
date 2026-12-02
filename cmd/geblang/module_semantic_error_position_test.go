package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportedModuleSemanticErrorsCarryPositionInEveryMode(t *testing.T) {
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
	files := map[string]string{
		"semantic_pos_donor.gb": "module semantic_pos_donor;\nexport func bump(): int { int x = 1; x = \"s\"; return x; }\n",
		"semantic_pos_relay.gb": "module semantic_pos_relay;\nimport semantic_pos_donor;\nexport func relay(): int { return semantic_pos_donor.bump(); }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "module semantic_pos_donor: line 2:38: cannot assign string to int x"
	cases := []struct{ name, source string }{
		{"direct", "import io;\nimport semantic_pos_donor;\nio.println(semantic_pos_donor.bump());\n"},
		{"nested", "import io;\nimport semantic_pos_relay;\nio.println(semantic_pos_relay.relay());\n"},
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
			if code == 0 || err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s mode %v: code %d err %v, want %q", tc.name, mode, code, err, want)
			}
			if out.Len() != 0 {
				t.Fatalf("%s mode %v: program ran: %q", tc.name, mode, out.String())
			}
		}
	}
}
