package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCheckFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func checkErrors(t *testing.T, path string) []checkDiagnostic {
	t.Helper()
	result, err := checkGeblangPath(checkConfig{Path: path, Lint: true})
	if err != nil {
		t.Fatal(err)
	}
	var errs []checkDiagnostic
	for _, d := range result.Diagnostics {
		if d.Severity == "error" {
			errs = append(errs, d)
		}
	}
	return errs
}

func TestCheckReportsErrorsInImportedModules(t *testing.T) {
	cases := map[string]struct {
		files   map[string]string
		imports string
		file    string
		line    int
		message string
	}{
		"inheritance cycle": {
			files:   map[string]string{"cdonor.gb": "module cdonor;\nexport class A extends B {}\nexport class B extends A {}\n"},
			imports: "cdonor", file: "cdonor.gb", line: 2, message: "inheritance cycle: A -> B -> A",
		},
		"kind mismatch": {
			files: map[string]string{
				"kbase.gb":  "module kbase;\nexport interface Shape {}\n",
				"kdonor.gb": "module kdonor;\nimport kbase;\nexport class Sq extends kbase.Shape {}\n",
			},
			imports: "kdonor", file: "kdonor.gb", line: 3, message: `"kbase.Shape" is not a class`,
		},
		"parse error": {
			files:   map[string]string{"pdonor.gb": "module pdonor;\nexport func f( { }\n"},
			imports: "pdonor", file: "pdonor.gb", line: 2, message: "expected type",
		},
		"transitive": {
			files: map[string]string{
				"tdonor.gb": "module tdonor;\nimport tleaf;\nexport func f(): int { return tleaf.g(); }\n",
				"tleaf.gb":  "module tleaf;\nexport func g(): int { return \"s\"; }\n",
			},
			imports: "tdonor", file: "tleaf.gb", line: 2, message: "cannot return string from g returning int",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeCheckFiles(t, dir, tc.files)
			writeCheckFiles(t, dir, map[string]string{"main.gb": "import io;\nimport " + tc.imports + ";\nio.println(1);\n"})
			errs := checkErrors(t, filepath.Join(dir, "main.gb"))
			found := false
			for _, d := range errs {
				if filepath.Base(d.File) == tc.file && d.Line == tc.line && strings.Contains(d.Message, tc.message) {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected %s:%d %q, got %+v", tc.file, tc.line, tc.message, errs)
			}
		})
	}
}

func TestCheckReportsCircularImports(t *testing.T) {
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"ca.gb":   "module ca;\nimport cb;\nexport func fa(): int { return cb.fb(); }\n",
		"cb.gb":   "module cb;\nimport ca;\nexport func fb(): int { return 2; }\n",
		"main.gb": "import io;\nimport ca;\nio.println(ca.fa());\n",
	})
	errs := checkErrors(t, filepath.Join(dir, "main.gb"))
	if len(errs) != 1 || filepath.Base(errs[0].File) != "cb.gb" || errs[0].Line != 2 || errs[0].Message != "circular import detected for ca (ca -> cb -> ca)" {
		t.Fatalf("expected one circular import error at cb.gb:2, got %+v", errs)
	}
	dirErrs := checkErrors(t, dir)
	if len(dirErrs) != 1 || !strings.Contains(dirErrs[0].Message, "circular import detected") {
		t.Fatalf("expected the cycle once when checking the directory, got %+v", dirErrs)
	}
}

func TestCheckReportsImportedModuleErrorOnce(t *testing.T) {
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"lib/shared.gb": "module shared;\nexport func g(): int { return \"s\"; }\n",
		"lib/a.gb":      "import io;\nimport shared;\nio.println(shared.g());\n",
		"lib/b.gb":      "import io;\nimport shared;\nio.println(shared.g());\n",
	})
	errs := checkErrors(t, filepath.Join(dir, "lib"))
	if len(errs) != 1 || filepath.Base(errs[0].File) != "shared.gb" {
		t.Fatalf("expected the shared module error once, got %+v", errs)
	}
}

func TestCheckSkipsPackageDependencies(t *testing.T) {
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"app/geblang.yaml": "name: app\nversion: 0.1.0\nsource: .\ndependencies:\n  dep:\n    path: ../dep\n",
		"app/main.gb":      "import io;\nimport dep;\nio.println(dep.g());\n",
		"dep/geblang.yaml": "name: dep\nversion: 0.1.0\nsource: .\n",
		"dep/dep.gb":       "module dep;\nimport broken;\nexport func g(): int { return 1; }\n",
		"dep/broken.gb":    "module broken;\nexport func h(): int { return \"s\"; }\n",
	})
	if errs := checkErrors(t, filepath.Join(dir, "app", "main.gb")); len(errs) != 0 {
		t.Fatalf("package dependency internals were checked: %+v", errs)
	}
}
