package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckNoLint_KeepsErrorsAndHidesLintWarnings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "app.gb")
	source := "import io;\nimport db;\ndb.Connection.close();\n"
	if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := checkGeblangPath(checkConfig{Path: file})

	if err != nil {
		t.Fatal(err)
	}
	if len(result.Diagnostics) != 1 || result.Diagnostics[0].Message != "db.Connection has no method close" {
		t.Fatalf("got %+v, want only the missing method", result.Diagnostics)
	}
}
