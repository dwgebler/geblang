package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCaughtTraceInTestMethodE2E pins the top-level frame of an error caught in a test method on both runtimes, cold and cached.
func TestCaughtTraceInTestMethodE2E(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	src := filepath.Join(dir, "trace_test.gb")
	source := `import test;
import io;
import errors;

func fail(): void {
    any z = 0;
    let q = 1 / z;
}

class TraceTest extends test.Test {
    @test
    func caught(): void {
        try { fail(); } catch (Error e) {
            let names = [];
            for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
            io.println("frames: ${names}");
        }
    }
}
`
	if err := os.WriteFile(src, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	frames := func(args ...string) string {
		out, err := exec.Command(bin, append([]string{"test"}, append(args, src)...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("geblang test %v: %v\n%s", args, err, out)
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "frames: ") {
				return line
			}
		}
		t.Fatalf("no frames line in:\n%s", out)
		return ""
	}
	cold := frames()
	if !strings.HasPrefix(cold, `frames: ["fail:7", "TraceTest.caught:13", "<top level>:`) || strings.HasSuffix(cold, `"<top level>:0"]`) {
		t.Fatalf("vm frames: %s", cold)
	}
	if warm := frames(); warm != cold {
		t.Fatalf("cached run differs: %s vs %s", warm, cold)
	}
	if eval := frames("--runtime=evaluator"); eval != cold {
		t.Fatalf("evaluator differs: %s vs vm %s", eval, cold)
	}
}
