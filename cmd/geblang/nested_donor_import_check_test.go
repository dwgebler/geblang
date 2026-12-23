package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func nestedDonorFiles() map[string]string {
	return map[string]string{
		"donors/iface.gb": "module iface;\nexport interface Labelled {\n    func label(string n): string { return n; }\n}\n",
		"donors/cls.gb":   "module cls;\nimport donors.iface as ifaces;\nfrom donors.iface import Labelled;\nexport class Thing implements ifaces.Labelled {}\nexport class Other implements Labelled {}\nexport func make(): int {\n    import donors.leaf;\n    return leaf.one();\n}\n",
		"donors/leaf.gb":  "module leaf;\nexport func one(): int { return 1; }\n",
	}
}

func TestCheck_NestedDonorImports_ResolveThroughTheImporter(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	writeCheckFiles(t, dir, nestedDonorFiles())
	writeCheckFiles(t, dir, map[string]string{"main.gb": "import io;\nimport donors.cls as things;\nio.println(things.Thing().label(\"x\"));\nio.println(things.make());\n"})

	// Act
	errs := checkErrors(t, filepath.Join(dir, "main.gb"))

	// Assert
	if len(errs) != 0 {
		t.Fatalf("expected no errors, got %+v", errs)
	}
}

func TestCheck_NestedDonorImports_StillReportUnresolvableAndTypeErrors(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	writeCheckFiles(t, dir, nestedDonorFiles())
	writeCheckFiles(t, dir, map[string]string{
		"donors/bad.gb": "module bad;\nimport donors.missing;\nimport donors.leaf;\nexport func f(): string { return leaf.one(); }\n",
		"main.gb":       "import io;\nimport donors.cls as things;\nimport donors.bad;\nio.println(things.Thing().label(1));\n",
	})

	// Act
	errs := checkErrors(t, filepath.Join(dir, "main.gb"))

	// Assert
	want := []struct {
		file    string
		line    int
		message string
	}{
		{"bad.gb", 2, "cannot resolve import donors.missing"},
		{"bad.gb", 4, "cannot return int from f returning string"},
		{"main.gb", 4, "things.Thing.label expects string for parameter 'n', got int"},
	}
	for _, w := range want {
		found := false
		for _, d := range errs {
			if filepath.Base(d.File) == w.file && d.Line == w.line && strings.Contains(d.Message, w.message) {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s:%d %q in %+v", w.file, w.line, w.message, errs)
		}
	}
	if len(errs) != len(want) {
		t.Fatalf("expected %d errors, got %+v", len(want), errs)
	}
}
