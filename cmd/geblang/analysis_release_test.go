package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runColdScript(t *testing.T, files map[string]string, main string) (string, int, error) {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	sourcePath := filepath.Join(dir, "main.gb")
	if err := os.WriteFile(sourcePath, []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	program, err := parseOnly(main)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code, err := runScript(sourcePath, nil, []byte(main), program, executionVMStrict, nil, &out, nil)
	return out.String(), code, err
}

const releaseShared = "module rel_shared;\nexport func tag(): string { return \"shared\"; }\n"

// A cold run drops the import check's parses once the entry's imports have loaded, and a later import re-parses what it needs.
func TestColdRunReleasesAnalysisAfterImports(t *testing.T) {
	files := map[string]string{
		"rel_shared.gb": releaseShared,
		"rel_eager.gb":  "module rel_eager;\nimport rel_shared;\nexport func name(): string { return \"eager+\" + rel_shared.tag(); }\n",
		"rel_late.gb":   "module rel_late;\nimport rel_shared;\nexport func name(): string { return \"late+\" + rel_shared.tag(); }\n",
	}
	main := "import io;\nimport rel_eager;\nfunc late(): string {\n    import rel_late;\n    return rel_late.name();\n}\nio.println(rel_eager.name());\nio.println(late());\n"
	analysisModuleCache.Release()
	out, code, err := runColdScript(t, files, main)
	if err != nil || code != 0 {
		t.Fatalf("code %d err %v out %q", code, err, out)
	}
	if out != "eager+shared\nlate+shared\n" {
		t.Fatalf("output %q", out)
	}
}

func TestColdRunHoldsNoParsesAfterImports(t *testing.T) {
	files := map[string]string{
		"rel_shared.gb": releaseShared,
		"rel_eager.gb":  "module rel_eager;\nimport rel_shared;\nexport func name(): string { return \"eager+\" + rel_shared.tag(); }\n",
	}
	analysisModuleCache.Release()
	out, code, err := runColdScript(t, files, "import io;\nimport rel_eager;\nio.println(rel_eager.name());\n")
	if err != nil || code != 0 || out != "eager+shared\n" {
		t.Fatalf("code %d err %v out %q", code, err, out)
	}
	if held := analysisModuleCache.Held(); held != 0 {
		t.Fatalf("analysis cache still holds %d parses", held)
	}
}

// A module first imported after the release still reports its analysis errors with their positions.
func TestLateImportAfterReleaseReportsAnalysisErrors(t *testing.T) {
	files := map[string]string{
		"rel_shared.gb": releaseShared,
		"rel_broken.gb": "module rel_broken;\nimport rel_shared;\nclass C {\n    static int n = 1;\n}\nexport func f(): int {\n    C c = C();\n    return c.n;\n}\n",
	}
	main := "import io;\nimport rel_shared;\nfunc late(): int {\n    import rel_broken;\n    return rel_broken.f();\n}\nio.println(rel_shared.tag());\nio.println(late());\n"
	analysisModuleCache.Release()
	out, code, err := runColdScript(t, files, main)
	want := "rel_broken.gb:8:14: C.n is a static field; read it as C.n"
	if code == 0 || err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("code %d err %v, want %q", code, err, want)
	}
	if out != "shared\n" {
		t.Fatalf("the error must come from the late import, after the body started: %q", out)
	}
}
