package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const brokenFieldDonor = "module %s;\nexport class Item {\n    public string name;\n}\nexport func make(): Item { return Item(); }\n"

func hasCheckError(errs []checkDiagnostic, fileSuffix string, line, column int, message string) bool {
	for _, d := range errs {
		if strings.HasSuffix(filepath.ToSlash(d.File), fileSuffix) && d.Line == line && d.Column == column && d.Rule == "parse" && d.Message == message {
			return true
		}
	}
	return false
}

func TestCheckReportsDependencyModuleParseErrors(t *testing.T) {
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"app/geblang.yaml":         "name: app\nversion: 0.1.0\nsource: src\ndependencies:\n  shared: ../shared\n",
		"app/src/main.gb":          "import io;\nimport shared.donor;\nio.println(donor.make().name);\n",
		"app/src/lazy.gb":          "import io;\nfunc run(): void {\n    import shared.helper as helper;\n    io.println(helper.answer());\n}\n",
		"shared/geblang.yaml":      "name: shared\nversion: 0.1.0\nsource: src\n",
		"shared/src/donor.gb":      strings.Replace(brokenFieldDonor, "%s", "shared.donor", 1),
		"shared/src/helper.gb":     "module shared.helper;\nimport shared.inner;\nexport func answer(): int { return inner.value(); }\n",
		"shared/src/inner.gb":      "module shared.inner;\nexport func value(): int { return 1 +; }\n",
		"shared/src/unimported.gb": "module shared.unimported;\nexport func f( { }\n",
	})
	errs := checkErrors(t, filepath.Join(dir, "app", "src", "main.gb"))
	if !hasCheckError(errs, "shared/src/donor.gb", 3, 19, "expected next token to be ;, got IDENT") {
		t.Fatalf("dependency parse error not reported: %+v", errs)
	}
	errs = checkErrors(t, filepath.Join(dir, "app", "src", "lazy.gb"))
	if !hasCheckError(errs, "shared/src/inner.gb", 2, 38, "expected expression, got ;") {
		t.Fatalf("transitive dependency parse error under a nested import not reported: %+v", errs)
	}
	for _, d := range errs {
		if strings.Contains(d.File, "unimported") {
			t.Fatalf("a module nothing imports was checked: %+v", d)
		}
	}
}

func TestCheckReportsSameModuleTestParseErrorsOnce(t *testing.T) {
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"donor.gb":      strings.Replace(brokenFieldDonor, "%s", "donor", 1),
		"donor_test.gb": "module donor;\nimport test;\nclass DonorTest extends test.Test {\n    @test\n    func makes(): void {\n        this.assertEquals(\"\", make().name);\n    }\n}\n",
	})
	errs := checkErrors(t, filepath.Join(dir, "donor_test.gb"))
	if len(errs) != 1 || !hasCheckError(errs, "donor.gb", 3, 19, "expected next token to be ;, got IDENT") {
		t.Fatalf("want only the module's parse error, got %+v", errs)
	}
	if errs = checkErrors(t, dir); len(errs) != 1 {
		t.Fatalf("checking the directory should report the parse error once, got %+v", errs)
	}
}
