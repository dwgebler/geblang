package main

import (
	"os/exec"
	"strings"
	"testing"
)

const topLevelOutputDonor = `module toplib;
import io;
init {
    io.println("donor loaded");
}
export func fail(): void {
    io.println("donor about to fail");
    throw ValueError("donor boom");
}
`

func TestTestFileFailureKeepsEarlierOutput(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"toplib.gb": topLevelOutputDonor,
		"throws_test.gb": `import io;
import test;
io.println("throws one");
io.println("throws two");
class T extends test.Test {
    @test
    func ok(): void { this.assertTrue(true); }
}
throw ValueError("top-level boom");
`,
		"exits_test.gb": `import io;
import sys;
import test;
io.println("exits one");
sys.exit(3);
`,
		"fault_test.gb": `import io;
import test;
io.println("fault one");
let z = 0;
io.println(1 / z);
`,
		"imported_test.gb": `import io;
import test;
import toplib;
io.println("imported one");
toplib.fail();
`,
	})
	want := map[string]string{
		"throws_test.gb":   "throws one\nthrows two\n",
		"exits_test.gb":    "exits one\n",
		"fault_test.gb":    "fault one\n",
		"imported_test.gb": "donor loaded\nimported one\ndonor about to fail\n",
	}
	for _, runtimeFlag := range []string{"--runtime=vm", "--runtime=evaluator"} {
		for _, jobs := range []string{"1", "4"} {
			for _, format := range []string{"summary", "verbose", "teamcity"} {
				out, err := exec.Command(bin, "test", runtimeFlag, "--jobs", jobs, "--format", format, fixture).CombinedOutput()
				if err == nil {
					t.Fatalf("%s jobs %s %s: want a failing run:\n%s", runtimeFlag, jobs, format, out)
				}
				text := string(out)
				for file, printed := range want {
					at := strings.Index(text, printed)
					fail := strings.Index(text, file+":")
					if at < 0 || fail < 0 || at > fail {
						t.Fatalf("%s jobs %s %s: want %q before the %s failure in:\n%s", runtimeFlag, jobs, format, printed, file, text)
					}
				}
			}
		}
	}
}
