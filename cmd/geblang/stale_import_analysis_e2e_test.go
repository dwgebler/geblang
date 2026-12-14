package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type staleImportProject struct {
	t     *testing.T
	bin   string
	dir   string
	cache string
}

func newStaleImportProject(t *testing.T, files map[string]string) *staleImportProject {
	p := &staleImportProject{t: t, bin: buildGeblangBinary(t, false), dir: t.TempDir(), cache: isolatedBytecodeCache(t)}
	for name, source := range files {
		p.write(name, source)
	}
	return p
}

func (p *staleImportProject) write(name, source string) {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.dir, name), []byte(source), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

func (p *staleImportProject) run(args ...string) (string, bool) {
	p.t.Helper()
	cmd := exec.Command(p.bin, args...)
	cmd.Dir = p.dir
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// cacheStamps maps every cached chunk to its modification time.
func (p *staleImportProject) cacheStamps() map[string]time.Time {
	p.t.Helper()
	files, err := filepath.Glob(filepath.Join(p.cache, "*", "*.gbc"))
	if err != nil {
		p.t.Fatal(err)
	}
	stamps := map[string]time.Time{}
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			p.t.Fatal(err)
		}
		stamps[f] = info.ModTime()
	}
	return stamps
}

// expectStale asserts that the warm VM run, the evaluator and a cold VM run all reject the program with want.
func (p *staleImportProject) expectStale(script, want string) {
	p.t.Helper()
	warm, ok := p.run(script)
	if ok || !strings.Contains(warm, want) {
		p.t.Fatalf("warm VM run after a dependency change: ok=%v\n%s", ok, warm)
	}
	again, ok := p.run(script)
	if ok || again != warm {
		p.t.Fatalf("second warm run: ok=%v\n%s", ok, again)
	}
	eval, ok := p.run("--disable-vm", script)
	if ok || eval != warm {
		p.t.Fatalf("evaluator disagrees with the warm VM run:\nvm:   %s\neval: %s", warm, eval)
	}
	if out, ok := p.run("cache", "clean"); !ok {
		p.t.Fatalf("cache clean: %s", out)
	}
	cold, ok := p.run(script)
	if ok || cold != warm {
		p.t.Fatalf("cold VM run disagrees with the warm run:\nwarm: %s\ncold: %s", warm, cold)
	}
}

func TestWarmCacheReanalysesAfterDirectDependencyChange(t *testing.T) {
	p := newStaleImportProject(t, map[string]string{
		"b.gb":    "module b;\nexport func f(int x): int { return x; }\n",
		"main.gb": "import io;\nimport b;\nfunc unused(): int { return b.f(1); }\nio.println(\"ok\");\n",
	})
	for i := 0; i < 2; i++ {
		if out, ok := p.run("main.gb"); !ok || out != "ok\n" {
			t.Fatalf("run %d: %v %q", i, ok, out)
		}
	}
	p.write("b.gb", "module b;\nexport func f(string x): string { return x; }\n")
	p.expectStale("main.gb", "line 3:31: b.f expects string for parameter 'x', got int")
	p.write("b.gb", "module b;\nexport func f(int x): int { return x; }\n")
	if out, ok := p.run("main.gb"); !ok || out != "ok\n" {
		t.Fatalf("after restoring b: %v %q", ok, out)
	}
}

func TestWarmCacheReanalysesAfterTransitiveClassChange(t *testing.T) {
	p := newStaleImportProject(t, map[string]string{
		"base.gb": "module base;\nexport class Base {\n    func m(int x): int { return x; }\n}\n",
		"mid.gb":  "module mid;\nimport base;\nexport class Child extends base.Base {\n}\n",
		"main.gb": "import io;\nimport mid;\nfunc unused(): int { return mid.Child().m(1); }\nio.println(\"ok\");\n",
	})
	if out, ok := p.run("main.gb"); !ok || out != "ok\n" {
		t.Fatalf("first run: %v %q", ok, out)
	}
	p.write("base.gb", "module base;\nexport class Base {\n    func m(string x): string { return x; }\n}\n")
	p.expectStale("main.gb", "mid.Child.m expects string for parameter 'x', got int")
}

func TestWarmCacheReanalysesAfterInterfaceDefaultChange(t *testing.T) {
	p := newStaleImportProject(t, map[string]string{
		"shape.gb": "module shape;\nexport interface Named {\n    func label(int n): string { return \"n${n}\"; }\n}\n",
		"impl.gb":  "module impl;\nimport shape;\nexport class Thing implements shape.Named {\n}\n",
		"main.gb":  "import io;\nimport impl;\nfunc unused(): string { return impl.Thing().label(1); }\nio.println(\"ok\");\n",
	})
	if out, ok := p.run("main.gb"); !ok || out != "ok\n" {
		t.Fatalf("first run: %v %q", ok, out)
	}
	p.write("shape.gb", "module shape;\nexport interface Named {\n    func tag(int n): string { return \"n${n}\"; }\n}\n")
	p.expectStale("main.gb", "line 3:45: impl.Thing has no method label")
}

func TestWarmCacheReanalysesImportedModuleAfterItsDependencyChanges(t *testing.T) {
	p := newStaleImportProject(t, map[string]string{
		"b.gb":      "module b;\nexport func f(int x): int { return x; }\n",
		"a.gb":      "module a;\nimport b;\nexport func g(): int { return 1; }\nfunc hidden(): int { return b.f(1); }\n",
		"main.gb":   "import io;\nimport a;\nio.println(a.g());\n",
		"a_test.gb": "import test;\nimport a;\nclass ATest extends test.Test {\n    @test\n    func g(): void { this.assertEquals(1, a.g()); }\n}\n",
	})
	if out, ok := p.run("main.gb"); !ok || out != "1\n" {
		t.Fatalf("first run: %v %q", ok, out)
	}
	if out, ok := p.run("test", "a_test.gb"); !ok {
		t.Fatalf("first test run: %s", out)
	}
	p.write("b.gb", "module b;\nexport func f(string x): string { return x; }\n")
	p.expectStale("main.gb", "a.gb:4:31: b.f expects string for parameter 'x', got int")
	for _, runtime := range []string{"vm", "evaluator"} {
		out, ok := p.run("test", "--runtime="+runtime, "a_test.gb")
		if ok || !strings.Contains(out, "a.gb:4:31: b.f expects string for parameter 'x', got int") {
			t.Fatalf("%s test run after a dependency change: ok=%v\n%s", runtime, ok, out)
		}
	}
}

func TestWarmCacheStaysWarmWhenDependenciesAreUnchanged(t *testing.T) {
	p := newStaleImportProject(t, map[string]string{
		"c.gb":     "module c;\nexport class Base {\n    func m(int x): int { return x; }\n}\n",
		"b.gb":     "module b;\nimport c;\nexport class Child extends c.Base {\n}\nexport func f(int x): int { return Child().m(x); }\n",
		"main.gb":  "import io;\nimport b;\nio.println(b.f(7));\n",
		"other.gb": "module other;\nexport func h(): int { return 1; }\n",
	})
	for i := 0; i < 2; i++ {
		if out, ok := p.run("main.gb"); !ok || out != "7\n" {
			t.Fatalf("run %d: %v %q", i, ok, out)
		}
	}
	before := p.cacheStamps()
	if len(before) != 3 {
		t.Fatalf("expected chunks for main, b and c, got %v", before)
	}
	time.Sleep(20 * time.Millisecond)
	p.write("other.gb", "module other;\nexport func h(): int { return 2; }\n")
	p.write("c.gb", "module c;\nexport class Base {\n    func m(int x): int { return x; }\n}\n")
	if out, ok := p.run("main.gb"); !ok || out != "7\n" {
		t.Fatalf("warm run: %v %q", ok, out)
	}
	after := p.cacheStamps()
	if len(after) != len(before) {
		t.Fatalf("cache entries changed: %v -> %v", before, after)
	}
	for f, stamp := range before {
		if !after[f].Equal(stamp) {
			t.Fatalf("%s was recompiled although no dependency changed", filepath.Base(f))
		}
	}
}
