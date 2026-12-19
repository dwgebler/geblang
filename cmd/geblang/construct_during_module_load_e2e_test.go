package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const loadingCallbackDriver = `import io;
import loading_callback_entry_donor as entry;

io.println(entry.labels);
io.println(entry.madeDuringLoad);
io.println(entry.subclass);
io.println(entry.viaFunction);
io.println(entry.viaClosure);
io.println(entry.viaBoundMethod);
io.println(entry.viaStatic);
io.println(entry.constructors);
io.println(entry.fields);
`

const loadingCallbackOutput = `["plain", "named"]
3
kind special
helper 3
closure 3
tag direct
static 3
1
["label"]
`

func loadingCallbackProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"loading_callback_entry_donor.gb", "loading_callback_maker_donor.gb", "loading_callback_base_donor.gb"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "tests", "crossmodule", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "main.gb"), []byte(loadingCallbackDriver), 0o644); err != nil {
		t.Fatal(err)
	}
	app := "import loading_callback_entry_donor as entry;\nimport io;\n\nexport func main(): void {\n    io.println(entry.labels);\n    io.println(entry.viaBoundMethod);\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "app.gb"), []byte(app), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestConstructDuringModuleLoad_MatchesOnBothBackendsAndCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	isolatedBytecodeCache(t)
	main := filepath.Join(loadingCallbackProject(t), "main.gb")

	vm, eval, vmErr, evalErr := runBothBackends(t, bin, main)
	cached, cachedErr := exec.Command(bin, main).CombinedOutput()

	assertParitySuccess(t, "construct during module load", vm, eval, vmErr, evalErr)
	if vm != loadingCallbackOutput {
		t.Fatalf("output:\n%s\nwant:\n%s", vm, loadingCallbackOutput)
	}
	if cachedErr != nil || string(cached) != loadingCallbackOutput {
		t.Fatalf("cached run: %v\n%s", cachedErr, cached)
	}
}

func TestConstructDuringModuleLoad_WorksInABuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := loadingCallbackProject(t)
	out := filepath.Join(t.TempDir(), "app")
	if data, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}

	got, err := exec.Command(out).CombinedOutput()

	if err != nil || string(got) != "[\"plain\", \"named\"]\ntag direct\n" {
		t.Fatalf("built binary: %v\n%s", err, got)
	}
}
