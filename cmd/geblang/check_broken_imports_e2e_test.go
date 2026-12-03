package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCheckReportsBrokenImportsWithoutKnockOnErrors(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"pedonor.gb": "module pedonor;\nexport func run(func(): void body): void { body(); }\n",
		"bad.gb":     "module bad;\nexport func g(): int { return 2 +; }\n",
		"direct.gb":  "import pedonor;\npedonor.run(() => 1);\n",
		"lazy.gb":    "import io;\nfunc f(): void { import bad; io.println(bad.g()); }\nf();\n",
		"method.gb":  "import io;\nclass C {\n    func m(): void { import bad; io.println(bad.g()); }\n}\nC().m();\n",
	})
	for file, want := range map[string]string{
		"direct.gb": "pedonor.gb:2:21: error[parse]: expected next token to be IDENT, got (",
		"lazy.gb":   "bad.gb:2:34: error[parse]: expected expression, got ;",
		"method.gb": "bad.gb:2:34: error[parse]: expected expression, got ;",
	} {
		cmd := exec.Command(bin, "check", "--strict", file)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil || !strings.Contains(text, want) {
			t.Fatalf("%s: err %v, output %q, want %q", file, err, text, want)
		}
		for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
			if !strings.Contains(line, "error[parse]") {
				t.Fatalf("%s: reported more than the parse errors: %q", file, text)
			}
		}
	}
}
