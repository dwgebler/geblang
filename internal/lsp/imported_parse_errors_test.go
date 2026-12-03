package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticsReportImportedModuleParseErrors(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"donor.gb":      "module donor;\nexport class Item {\n    public string name;\n}\nexport func make(): Item { return Item(); }\n",
		"relay.gb":      "module relay;\nimport donor;\nexport func f(): int { return 1; }\n",
		"donor_test.gb": "module donor;\nimport test;\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := newTestServer()
	main := filepath.Join(dir, "main.gb")
	source := "import io;\nimport relay;\nfunc g(): void {\n    import donor;\n    io.println(donor.make().name);\n}\nio.println(relay.f());\n"
	donorPath := filepath.Join(dir, "donor.gb")
	want := "parse module donor: " + donorPath + ":3:19: expected next token to be ;, got IDENT"
	var lines []int
	for _, d := range s.analyze(pathToURI(main), source) {
		if d.Severity == 1 && d.Code == "parse" && strings.HasSuffix(d.Message, want[len("parse module donor: "):]) {
			lines = append(lines, d.Range.Start.Line)
		}
	}
	if len(lines) != 2 || lines[0] != 1 || lines[1] != 3 {
		t.Fatalf("want the donor parse error at the relay import and the nested import, got lines %v", lines)
	}
	testDiags := s.analyze(pathToURI(filepath.Join(dir, "donor_test.gb")), files["donor_test.gb"])
	if len(testDiags) != 1 || testDiags[0].Range.Start.Line != 0 || !strings.HasSuffix(testDiags[0].Message, "donor.gb:3:19: expected next token to be ;, got IDENT") {
		t.Fatalf("want the declared module's parse error at the top of the test file, got %+v", testDiags)
	}
}
