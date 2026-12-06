package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShadowedBuiltinImportErrorsNameTheShadowedFile(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"browser.gb": "module browser;\n\nexport func hi(): string {\n    return \"hi\";\n}\n",
		"relay.gb":   "module relay;\nimport browser;\n\nexport func greet(): string {\n    return browser.hi;\n}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	note := " (" + filepath.Join(dir, "browser.gb") + " is shadowed by the built-in browser module; rename it)"
	cases := []struct {
		source, want string
	}{
		{"from browser import hi;\nimport io;\nio.println(hi());\n", "from browser import hi: hi is not exported" + note},
		{"import browser;\nimport io;\nfunc f(): void { io.println(browser.hi); }\nf();\n", "module browser has no export hi" + note},
		{"import relay;\nimport io;\nio.println(relay.greet());\n", "module browser has no export hi" + note},
		{"import json;\nimport io;\nfunc f(): void { io.println(json.hi); }\nf();\n", "module json has no export hi\n"},
	}
	for _, tc := range cases {
		_, _, evErr, vmErr := parityModulesDirWithErrors(t, dir, tc.source)
		if evErr == nil || vmErr == nil {
			t.Fatalf("%q: want errors, got evaluator %v, vm %v", tc.source, evErr, vmErr)
		}
		if evErr.Error() != vmErr.Error() {
			t.Fatalf("%q: evaluator and VM differ:\nevaluator: %v\nvm: %v", tc.source, evErr, vmErr)
		}
		if !strings.Contains(evErr.Error()+"\n", tc.want) {
			t.Fatalf("%q: want %q in %q", tc.source, tc.want, evErr.Error())
		}
	}
}
