package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestImportLoadFailure_NothingRunsFirstOnEveryLaneAndBuild(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: loadorder\nversion: 0.0.1\n",
		"thrower.gb": `module thrower;
init {
    throw Error("boom at load");
}
export func f(): int { return 1; }
`,
		"middle.gb": `module middle;
import io;
init {
    io.println("ran middle init");
}
from thrower import f;
export func g(): int { return f(); }
`,
		"script.gb": `import io;
io.println("ran before");
import middle;
io.println("ran after");
`,
		"app.gb": `module app;
import io;
init {
    io.println("ran app init");
}
import middle;
export func main(list<string> args): int {
    io.println("ran main ${middle.g()}");
    return 0;
}
`,
		"app_test.gb": `import test;
import io;
io.println("ran before");
import middle;
class AppTest extends test.Test {
    @test
    func runs(): void { io.println("ran ${middle.g()}"); }
}
`,
	})

	for _, lane := range runEveryLane(t, bin, dir, "script.gb", "app_test.gb") {
		if lane.name == "check" {
			continue
		}
		if msg := rejectionMismatch(lane, "boom at load"); msg != "" {
			t.Fatal(msg)
		}
	}
	out := filepath.Join(dir, "loadorder")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, built)
	}
	ran, runErr := exec.Command(out).CombinedOutput()
	if msg := rejectionMismatch(laneResult{name: "built binary", output: string(ran), failed: runErr != nil}, "boom at load"); msg != "" {
		t.Fatal(msg)
	}
}
