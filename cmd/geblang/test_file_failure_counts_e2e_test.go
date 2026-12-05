package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestFailedTestFilesCountInEveryFormat(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"fine_test.gb":   "import test;\nclass F extends test.Test {\n    @test\n    func ok(): void { this.assertTrue(true); }\n}\n",
		"throws_test.gb": "import io;\nimport test;\nio.println(\"before\");\nthrow ValueError(\"top [boom] it's\");\n",
		"exits_test.gb":  "import test;\nimport sys;\nsys.exit(3);\n",
		"parse_test.gb":  "import test;\nlet x = ;\n",
		"import_test.gb": "import test;\nimport nosuchmodule;\n",
		"destructor_test.gb": "import test;\nimport sys;\nclass R {\n    func ~R() { sys.exit(4); }\n}\nlet keep = R();\n" +
			"class T extends test.Test {\n    @test\n    func ok(): void { this.assertTrue(true); }\n}\n",
	})
	failedFiles := []string{"throws_test.gb", "exits_test.gb", "parse_test.gb", "import_test.gb", "destructor_test.gb"}
	counts := "total=7 failed=5 passed=2 skipped=0"
	for _, runtimeFlag := range []string{"--runtime=vm", "--runtime=evaluator"} {
		for _, jobs := range []string{"1", "3"} {
			for _, format := range []string{"summary", "verbose", "teamcity"} {
				out, err := exec.Command(bin, "test", runtimeFlag, "--jobs", jobs, "--format", format, fixture).CombinedOutput()
				text := string(out)
				if err == nil {
					t.Fatalf("%s jobs %s %s: want a failing run:\n%s", runtimeFlag, jobs, format, text)
				}
				want := []string{"tests: " + counts}
				if format == "teamcity" {
					want = []string{"##teamcity[message text='tests: " + counts + "' status='NORMAL']",
						"throws_test.gb' message='uncaught ValueError: top |[boom|] it|'s'"}
					for _, file := range failedFiles {
						want = append(want, "/"+file+"' locationHint='file://", "/"+file+"']", "/"+file+"' message='")
					}
				}
				for _, line := range want {
					if !strings.Contains(text, line) {
						t.Fatalf("%s jobs %s %s: missing %q in:\n%s", runtimeFlag, jobs, format, line, text)
					}
				}
			}
		}
	}
}
