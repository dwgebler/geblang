package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const overloadedDefaultsDonor = `module ovdonor;
export interface Fancy {
    func pick(int a): string { return "int ${a}"; }
    func pick(string a): string { return "str ${a}"; }
}
export class Donor implements Fancy {}
export enum Shade implements Fancy {
    Dark;
}
`

const overloadedDefaultsApp = `module app;
import io;
import ovdonor;
class Deco implements ovdonor.Fancy {}
class Sub extends Deco {}
enum Tone implements ovdonor.Fancy {
    Warm;
}
export func main(): void {
    func held = Sub().pick;
    io.println([Deco().pick(1), Sub().pick("a"), Sub().pick(a: "b"), held("c")]);
    io.println([Tone.Warm.pick(2), Tone.Warm.pick("d"), ovdonor.Donor().pick("e"), ovdonor.Shade.Dark.pick("f")]);
}
`

func TestOverloadedInterfaceDefaultsAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: overloaded_defaults\nversion: 0.0.0\n",
		"ovdonor.gb":   overloadedDefaultsDonor,
		"app.gb":       overloadedDefaultsApp,
		"runner.gb":    "import app;\napp.main();\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "[\"int 1\", \"str a\", \"str b\", \"str c\"]\n[\"int 2\", \"str d\", \"str e\", \"str f\"]\n"
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(bin, args...)
	}
	executable := filepath.Join(dir, "overloaded-defaults")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"ovdonor.gb", "app.gb", "runner.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
}
