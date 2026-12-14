package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInterfaceErrors_FirstReportedErrorIsStableAcrossRunsAndBackends(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := writeTestCorpus(t, map[string]string{"main.gb": `interface N { func n(): string; }
interface Y { func y(): int; }
interface T { func t(): int; }
class C2 implements N { func n(): int { return 1; } }
class C4 implements Y { }
class C5 implements T { }
`})
	script := filepath.Join(dir, "main.gb")
	first := func(args ...string) string {
		out, _ := exec.Command(bin, append(args, script)...).CombinedOutput()
		text := strings.ReplaceAll(string(out), dir+string(filepath.Separator), "")
		return strings.SplitN(strings.TrimSpace(text), "\n", 2)[0]
	}

	// Act
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		seen["vm: "+first("run")] = true
		seen["eval: "+first("run", "--disable-vm")] = true
		seen["check: "+first("check")] = true
	}

	// Assert
	want := map[string]bool{
		"vm: line 4:7: class C2 implements N but is missing compatible method n():string":             true,
		"eval: line 4:7: class C2 implements N but is missing compatible method n():string":           true,
		"check: main.gb:4:7: error[semantic]: class C2 implements N but is missing compatible method": true,
	}
	for line := range seen {
		matched := false
		for prefix := range want {
			if strings.HasPrefix(line, prefix) {
				matched = true
			}
		}
		if !matched {
			t.Fatalf("unexpected or unstable first error %q among %v", line, seen)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("first errors varied between runs: %v", seen)
	}
}
