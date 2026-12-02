package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecoratorArgs_NonLiteralFieldArgument_RejectedOnEveryLane(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"app.gb": `import io;
func boom(): int { return 3; }
func scaled(int k, int v): int { return v * k; }
class A {
    @scaled(boom()) int x = 1;
}
io.println("ran");
`,
		"app_test.gb": `import test;
func boom(): int { return 3; }
func scaled(int k, int v): int { return v * k; }
class A {
    @scaled(boom()) int x = 1;
}
import io;
class AppTest extends test.Test {
    @test
    func runs(): void { io.println("ran"); }
}
`,
	})

	lanes := runEveryLane(t, bin, dir, "app.gb", "app_test.gb")

	for _, lane := range lanes {
		if msg := rejectionMismatch(lane, "5:13", "decorator @scaled: unsupported decorator argument expression boom()"); msg != "" {
			t.Fatal(msg)
		}
	}
}

func TestDecoratorArgs_NonLiteralStaticFieldArgumentInDonor_RejectedOnEveryLaneAndBuild(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: decoratorargs\nversion: 0.0.1\n",
		"decodonor.gb": `module decodonor;
let xs = [1, 2, 3, 4];
func scaled(int k, int v): int { return v * k; }
export class A {
    @scaled(xs[3]) static int x = 1;
}
`,
		"app.gb": `module app;
import io;
import decodonor;
export func main(list<string> args): int {
    io.println("ran ${decodonor.A.x}");
    return 0;
}
`,
		"app_test.gb": `import test;
import io;
import decodonor;
class AppTest extends test.Test {
    @test
    func runs(): void { io.println("ran ${decodonor.A.x}"); }
}
`,
	})

	lanes := runEveryLane(t, bin, dir, "app.gb", "app_test.gb")
	out := filepath.Join(dir, "decoratorargs")
	built, buildErr := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput()

	for _, lane := range lanes {
		if msg := rejectionMismatch(lane, "decodonor", "5:13", "decorator @scaled: unsupported decorator argument expression xs[3]"); msg != "" {
			t.Fatal(msg)
		}
	}
	if buildErr == nil || !strings.Contains(string(built), "decodonor") || !strings.Contains(string(built), "5:13") || !strings.Contains(string(built), "unsupported decorator argument expression xs[3]") {
		t.Fatalf("build should fail on the donor: err %v, output %s", buildErr, built)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed build wrote a binary: stat err %v", err)
	}
}
