package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const overrideReturnDonor = `module ovrdonor;
export class Base {
    func value(): int { return 1; }
    func total(): int { return this.value() + 1; }
}
`

func TestOverrideReturn_CrossModuleMismatchFailsEveryEntryPoint(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: ovrapp\nversion: 0.0.1\n",
		"ovrdonor.gb":  overrideReturnDonor,
		"ovrmid.gb": `module ovrmid;
import ovrdonor;
export class Child extends ovrdonor.Base { func value(): string { return "x"; } }
`,
		"app.gb": `module app;
import io;
import ovrmid;
export func main(list<string> args): int {
    io.println(ovrmid.Child().total());
    return 0;
}
`,
		"script.gb": `import io;
import ovrmid;
io.println(ovrmid.Child().total());
`,
		"ovr_test.gb": `import test;
import ovrmid;
class OvrTest extends test.Test { @test func t(): void { this.assertEquals(2, ovrmid.Child().total()); } }
`,
	})
	want := "method Child.value returns string but overrides ovrdonor.Base.value, which returns int"
	run := func(args ...string) string {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("geblang %v succeeded:\n%s", args, out)
		}
		return string(out)
	}

	// Act
	outputs := map[string]string{
		"check":      run("check", "script.gb"),
		"run vm":     run("run", "script.gb"),
		"run eval":   run("run", "--disable-vm", "script.gb"),
		"run cached": run("run", "script.gb"),
		"test vm":    run("test", "ovr_test.gb"),
		"test eval":  run("test", "--runtime=evaluator", "ovr_test.gb"),
		"build":      run("build", "--entry", "app", "--out", filepath.Join(dir, "ovrbin"), dir),
	}

	// Assert
	for name, out := range outputs {
		if !strings.Contains(out, want) {
			t.Errorf("%s: missing %q in:\n%s", name, want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ovrbin")); !os.IsNotExist(err) {
		t.Fatalf("failed build wrote a binary: %v", err)
	}
}

func TestOverrideReturn_ParentChangeInvalidatesCachedChild(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"ovrdonor.gb": overrideReturnDonor,
		"main.gb": `import io;
import ovrdonor;
class Child extends ovrdonor.Base { func value(): int { return 9; } }
io.println(Child().total());
`,
	})
	run := func() (string, error) {
		cmd := exec.Command(bin, "run", "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run(); err != nil || strings.TrimSpace(out) != "10" {
		t.Fatalf("first run: %v\n%s", err, out)
	}

	// Act
	writeFixtureFiles(t, dir, map[string]string{"ovrdonor.gb": strings.Replace(overrideReturnDonor, "func value(): int { return 1; }", "func value(): string { return \"s\"; }", 1)})
	out, err := run()

	// Assert
	if err == nil || !strings.Contains(out, "method Child.value returns int but overrides ovrdonor.Base.value, which returns string") {
		t.Fatalf("cached child not rechecked: %v\n%s", err, out)
	}
}
