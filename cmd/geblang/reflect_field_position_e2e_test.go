package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReflectFieldPositionAcrossCachedAndBuiltRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/reflect/field_position_iface_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":                  "name: fieldposition\n",
		"field_position_iface_donor.gb": string(donor),
		"main.gb": `module main;
import field_position_iface_donor as donor;
import io;
import reflect;

interface Named { string title; string label; }
class Input implements donor.Stamped, Named { string own; ?donor.Crate<donor.Address> crate; }

export func main(list<string> args): void {
    for (f in reflect.fields(Input)) {
        io.println("${f["name"]} ${f["position"]}");
        if (f.contains("typeArguments")) {
            io.println(f["typeArguments"][0] == donor.Address);
        }
    }
    io.println(reflect.className(reflect.parameters(donor.take)[0]["typeArguments"][0]));
}
`,
	}
	for file, content := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "author 3\ncrate 1\ntrue\nlabel 5\nown 0\ntitle 4\nzoned 2\nHidden\n"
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
	out := filepath.Join(dir, "fieldposition")
	run(bin, "build", "--entry", "main", "--out", out, dir)
	if got := run(out); got != want {
		t.Fatalf("built: got %q, want %q", got, want)
	}
}
