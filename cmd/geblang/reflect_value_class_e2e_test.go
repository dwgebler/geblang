package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReflectDictValueClassAcrossCachedAndBuiltRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/reflect/value_class_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":         "name: valueclass\n",
		"value_class_donor.gb": string(donor),
		"main.gb": `module main;
import io;
import reflect;
import value_class_donor as donor;

class Local { string label = ""; }
class Holder { dict<string, Local> local = {}; ?dict<int, donor.Address> remote = null; }

func name(any cls): string { return cls == null ? "null" : reflect.className(cls); }

export func main(list<string> args): void {
    for (entry in reflect.fields(Holder)) {
        let field = entry as dict<string, any>;
        io.println("${field["name"]} ${name(field["valueClass"])}");
    }
    io.println("book ${name((reflect.fields(donor.Book)[0] as dict<string, any>)["valueClass"])}");
    io.println("return ${name((reflect.returnClass(donor.byCode) as dict<string, any>)["valueClass"])}");
}
`,
	}
	for file, content := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "local Local\nremote Address\nbook Address\nreturn Address\n"
	run := func(executable string, args ...string) string {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		got, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", executable, args, err, got)
		}
		return string(got)
	}
	for _, args := range [][]string{{"-m", "main"}, {"-m", "main"}, {"--disable-vm", "-m", "main"}} {
		if got := run(bin, args...); got != want {
			t.Fatalf("%v: got %q, want %q", args, got, want)
		}
	}
	out := filepath.Join(dir, "valueclass")
	run(bin, "build", "--entry", "main", "--out", out, dir)
	if got := run(out); got != want {
		t.Fatalf("built: got %q, want %q", got, want)
	}
}
