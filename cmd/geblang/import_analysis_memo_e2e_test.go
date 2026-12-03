package main

import (
	"os/exec"
	"testing"
)

func TestImportAnalysisSharedAcrossImportChains(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	warnSrc := "module shared;\nexport func f(): int { int z = 0; if (z == 1) { decimal d = 1 / 0; } return 1; }\n"
	errSrc := "module shared;\nexport func f(): int { return \"x\"; }\n"
	tree := map[string]string{
		"mid.gb":      "module mid;\nimport shared;\nexport func g(): int { return shared.f() + 1; }\n",
		"lib/deep.gb": "module lib.deep;\nimport shared;\nimport mid;\nexport func h(): int { return shared.f() + mid.g(); }\n",
		"main.gb":     "import io;\nimport lib.deep;\nimport mid;\nimport shared;\nio.println(deep.h() + mid.g() + shared.f());\n",
		"lazy.gb":     "import io;\nfunc load(): int { import lib.deep; return deep.h(); }\nio.println(\"ran\");\nio.println(load());\n",
	}
	run := func(args ...string) string {
		t.Helper()
		clean := exec.Command(bin, "cache", "clean")
		clean.Dir = dir
		if out, err := clean.CombinedOutput(); err != nil {
			t.Fatalf("cache clean: %v %s", err, out)
		}
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	tree["shared.gb"] = warnSrc
	writeTree(t, dir, tree)
	warned := "warning: module shared: \"/\" by literal zero always throws at runtime\n6\n"
	for _, args := range [][]string{{"main.gb"}, {"--disable-vm", "main.gb"}} {
		if got := run(args...); got != warned {
			t.Fatalf("%v: got %q, want %q", args, got, warned)
		}
	}
	writeTree(t, dir, map[string]string{"shared.gb": errSrc})
	if got, want := run("main.gb"), "shared.gb:2:31: cannot return string from f returning int\n"; got != want {
		t.Fatalf("main.gb: got %q, want %q", got, want)
	}
	lazy := "ran\nuncaught RuntimeError: module lib.deep: shared.gb:2:31: cannot return string from f returning int\n  at load (line 2)\n  at <top level> (line 4)\n"
	for _, args := range [][]string{{"lazy.gb"}, {"--disable-vm", "lazy.gb"}} {
		if got := run(args...); got != lazy {
			t.Fatalf("%v: got %q, want %q", args, got, lazy)
		}
	}
}
