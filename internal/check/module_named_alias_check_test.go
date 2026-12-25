package check

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheckFile_AliasNamedLikeAnotherModule_ReadsTypesOfTheImportedModule(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	src := "import http as nh;\nimport io;\nimport json as re;\nimport web.http as http;\n" +
		"func pick(nh.Request r): string { return \"native\"; }\nfunc pick(http.Request r): string { return \"web\"; }\n" +
		"func bare(Request r): string { return \"native\"; }\nfunc bare(http.Request r): string { return \"web\"; }\n" +
		"io.println(pick);\nio.println(bare);\n"
	opts := classCheckOpts(dir)
	opts.Lint = true

	// Act
	_, diags := Source(filepath.Join(dir, "main.gb"), src, opts)

	// Assert
	if hasError(diags) {
		t.Fatalf("valid program rejected: %v", diags)
	}
	unused := slices.DeleteFunc(diags, func(d Diagnostic) bool { return d.Rule != "unused-import" })
	if len(unused) != 1 || !strings.Contains(unused[0].Message, "import json") {
		t.Fatalf("want only the unused json import reported, got %v", unused)
	}
}
