package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTestCommand_DirectorySkipsVendorAndHiddenUnlessNamed(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	suite := func(class string) string {
		return "import test;\n\nclass " + class + " extends test.Test {\n    @test\n    func runs(): void {\n        this.assertTrue(true);\n    }\n}\n"
	}
	dir := writeProject(t, map[string]string{
		"geblang.yaml":                        "name: app\nversion: 0.0.0\nsource: src\n",
		"tests/app_test.gb":                   suite("AppTest"),
		"tests/deep/more_test.gb":             suite("DeepTest"),
		"tests/vendor/nested_test.gb":         suite("NestedVendorTest"),
		"vendor/dep/tests/dep_test.gb":        suite("DepTest"),
		"vendor/dep/vendor/other/old_test.gb": suite("OtherTest"),
		".hidden/stray_test.gb":               suite("HiddenTest"),
		"vendors/kept_test.gb":                suite("VendorsTest"),
	})
	all := []string{"AppTest", "DeepTest", "NestedVendorTest", "DepTest", "OtherTest", "HiddenTest", "VendorsTest"}

	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"project", []string{"."}, "AppTest DeepTest VendorsTest"},
		{"project, parallel", []string{"--jobs", "2", "."}, "AppTest DeepTest VendorsTest"},
		{"project, evaluator", []string{"--runtime", "evaluator", "."}, "AppTest DeepTest VendorsTest"},
		{"absolute path", []string{dir}, "AppTest DeepTest VendorsTest"},
		{"named vendor folder", []string{"vendor"}, "DepTest"},
		{"named package", []string{"vendor/dep/"}, "DepTest"},
		{"named hidden folder", []string{".hidden"}, "HiddenTest"},
		{"named file", []string{"vendor/dep/vendor/other/old_test.gb"}, "OtherTest"},
		{"project and package", []string{"tests", "vendor/dep"}, "AppTest DeepTest DepTest"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, code := runIn(dir, bin, append([]string{"test", "--verbose"}, c.args...)...)

			ran := []string{}
			for _, class := range all {
				if strings.Contains(out, class) {
					ran = append(ran, class)
				}
			}
			if got := strings.Join(ran, " "); code != 0 || got != c.want {
				t.Fatalf("exit %d, ran %q, want %q\n%s", code, got, c.want, out)
			}
		})
	}
	t.Run("from inside the package", func(t *testing.T) {
		out, code := runIn(filepath.Join(dir, "vendor", "dep"), bin, "test", "--verbose", ".")

		if code != 0 || !strings.Contains(out, "DepTest") || strings.Contains(out, "OtherTest") {
			t.Fatalf("exit %d\n%s", code, out)
		}
	})
}
