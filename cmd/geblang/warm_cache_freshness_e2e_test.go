package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/tmpenv"
)

func (p *staleImportProject) expectOutput(label, script, want string) {
	p.t.Helper()
	if got, ok := p.run(script); !ok || got != want {
		p.t.Fatalf("%s: ok=%v got %q, want %q", label, ok, got, want)
	}
}

// Several importers share each dependency, so one process checks the same files under many search paths.
func TestWarmCacheNoticesTransitiveTypeChangeThroughSharedImporters(t *testing.T) {
	p := newStaleImportProject(t, map[string]string{
		"funds.gb":  "module funds;\nexport type Cash = int;\n",
		"wallet.gb": "module wallet;\nimport funds;\nexport type Coin = funds.Cash;\n",
		"shop.gb":   "module shop;\nimport wallet;\nexport func take(wallet.Coin c): string { return \"${typeof(c)}\"; }\n",
		"till.gb":   "module till;\nimport wallet;\nimport funds;\nexport func ring(funds.Cash c): string { return \"${typeof(c)}\"; }\n",
		"main.gb": `import io;
import shop;
import till;
func attempt(any v): string {
    try {
        return shop.take(v);
    } catch (TypeError e) {
        return "rejected";
    }
}
io.println("${attempt(5)} ${attempt(2.5)} ${till.ring(1)}");
`,
	})
	p.expectOutput("cold", "main.gb", "int rejected int\n")
	p.expectOutput("cached", "main.gb", "int rejected int\n")
	p.write("funds.gb", "module funds;\nexport type Cash = decimal;\n")
	p.expectOutput("after the edit", "main.gb", "rejected decimal decimal\n")
	p.expectOutput("cached after the edit", "main.gb", "rejected decimal decimal\n")
}

// A module that appears earlier on the search path must be picked up by a warm run, not only an edit of the resolved file.
func TestWarmCacheNoticesANewlyShadowingDependency(t *testing.T) {
	p := newStaleImportProject(t, map[string]string{
		"b.gb":    "module b;\nimport helper;\nexport func g(): int { return helper.f(1); }\n",
		"main.gb": "import io;\nimport b;\nio.println(b.g());\n",
	})
	lib := t.TempDir()
	if err := os.WriteFile(filepath.Join(lib, "helper.gb"), []byte("module helper;\nexport func f(int x): int { return x; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, bool) {
		t.Helper()
		cmd := exec.Command(p.bin, args...)
		cmd.Dir = p.dir
		cmd.Env = append(os.Environ(), "GEBLANG_PATH="+lib)
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	for _, label := range []string{"cold", "cached"} {
		if out, ok := run("main.gb"); !ok || out != "1\n" {
			t.Fatalf("%s: ok=%v %q", label, ok, out)
		}
	}
	p.write("helper.gb", "module helper;\nexport func f(string x): string { return x; }\n")
	want := "b.gb:3:38: helper.f expects string for parameter 'x', got int"
	for _, label := range []string{"warm", "warm again"} {
		if out, ok := run("main.gb"); ok || !strings.Contains(out, want) {
			t.Fatalf("%s run after a shadowing module appeared: ok=%v\n%s", label, ok, out)
		}
	}
}

// A built binary's extraction cache must re-check the extracted sources it loads, as a source run does.
func TestBuiltBinaryNoticesAnEditedExtractedDependency(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(root, name, source string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(dir, "geblang.yaml", "name: freshbundle\nversion: 0.0.1\n")
	write(dir, "funds.gb", "module funds;\nexport type Cash = int;\n")
	write(dir, "wallet.gb", "module wallet;\nimport funds;\nexport func accept(funds.Cash c): string { return \"${typeof(c)}\"; }\n")
	write(dir, "app.gb", `module app;
import io;
import wallet;
func attempt(any v): string {
    try {
        return wallet.accept(v);
    } catch (TypeError e) {
        return "rejected";
    }
}
export func main(list<string> args): int {
    io.println("${attempt(5)} ${attempt(2.5)}");
    return 0;
}
`)
	out := filepath.Join(dir, "app-bin")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	runDir, tmp := t.TempDir(), t.TempDir()
	run := func(label, want string) {
		t.Helper()
		cmd := exec.Command(out)
		cmd.Dir = runDir
		cmd.Env = tmpenv.With(os.Environ(), tmp)
		got, err := cmd.CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("%s: %v got %q, want %q", label, err, got, want)
		}
	}
	run("first run", "int rejected\n")
	run("extracted run", "int rejected\n")
	extracted, err := filepath.Glob(filepath.Join(tmp, "geblang-*"))
	if err != nil || len(extracted) != 1 {
		t.Fatalf("extraction dir: %v %v", extracted, err)
	}
	write(filepath.Join(extracted[0], "src"), "funds.gb", "module funds;\nexport type Cash = decimal;\n")
	run("after editing an extracted dependency", "rejected decimal\n")
	run("cached after the edit", "rejected decimal\n")
}
