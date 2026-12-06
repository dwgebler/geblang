package check

import (
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/modules"
)

func TestShadowedBuiltinMemberErrorsNameTheShadowedFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "browser.gb"), []byte("module browser;\nexport func hi(): string { return \"hi\"; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{root}), CrossModule: true, NativeSymbols: evaluator.CachedNativeModuleSymbols()}
	note := " (" + filepath.Join(root, "browser.gb") + " is shadowed by the built-in browser module; rename it)"
	for _, tc := range []struct{ source, want string }{
		{"import browser;\nimport io;\nio.println(browser.hi());\n", "browser has no exported member hi" + note},
		{"from browser import hi;\n", "browser has no exported member hi" + note},
		{"import browser;\nbrowser.hi = 1;\n", "browser has no exported member hi" + note},
		{"import json;\nimport io;\nio.println(json.hi());\n", "json has no exported member hi"},
	} {
		file := filepath.Join(root, "main.gb")
		_, diags := Source(file, tc.source, opts)
		found := false
		for _, d := range diags {
			if d.Rule == "import" && d.Message == tc.want {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q: want import error %q, got %+v", tc.source, tc.want, diags)
		}
	}
}

func TestShadowedBuiltinUnusedMembersReportNothingAtTheImport(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "json.gb"), []byte("module json;\nexport func hi(): string { return \"hi\"; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "main.gb")
	_, diags := Source(file, "import json;\nimport io;\nio.println(json.stringify([1]));\n", Options{Resolver: modules.NewResolver([]string{root}), CrossModule: true, NativeSymbols: evaluator.CachedNativeModuleSymbols()})
	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Fatalf("a native member that exists must not error: %+v", diags)
		}
	}
}
