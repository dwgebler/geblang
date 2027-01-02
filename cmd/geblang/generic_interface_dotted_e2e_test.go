package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGenericInterfaceFields_DottedModule_SameFromCacheAndBuilt(t *testing.T) {
	// Arrange
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "shop"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"geblang.yaml":      "name: dotted\nversion: 0.0.1\n",
		"shop/models.gb":    "module shop.models;\nexport class User {}\n",
		"shop/other.gb":     "module shop.other;\nexport class User {}\n",
		"shop/contracts.gb": "module shop.contracts;\nexport interface Keyed<T> { T key; }\n",
		"app.gb": `module app;
import io;
import shop.contracts;
import shop.models;
import shop.other;
class One implements contracts.Keyed<models.User> {}
class Many implements contracts.Keyed<list<models.User>> {}
func put(any o, any v): string { try { o.key = v; return "ok"; } catch (TypeError e) { return "refused"; } }
export func main(list<string> args): int {
    io.println([put(One(), models.User()), put(One(), other.User()), put(Many(), [models.User()]), put(Many(), [other.User()])]);
    return 0;
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	built := filepath.Join(dir, "dotted")
	build := exec.Command(bin, "build", "--entry", "app", "--out", built, dir)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	want := `["ok", "refused", "ok", "refused"]` + "\n"
	for _, run := range []struct {
		name string
		args []string
	}{
		{"first run", []string{bin, "app.gb"}},
		{"cached run", []string{bin, "app.gb"}},
		{"evaluator", []string{bin, "--disable-vm", "app.gb"}},
		{"built program", []string{built}},
	} {
		// Act
		cmd := exec.Command(run.args[0], run.args[1:]...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()

		// Assert
		if err != nil || string(out) != want {
			t.Fatalf("%s: %v, got %q, want %q", run.name, err, out, want)
		}
	}
}
