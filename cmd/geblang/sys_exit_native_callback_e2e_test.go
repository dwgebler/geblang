package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"geblang/internal/tmpenv"
)

const sysExitNativeCallbackProgram = `module main;
import io;
import json;
import sys;
import callbackdonor;

class Serializes { func __serialize(): dict { sys.exit(52); return {}; } }

func caught(): void {
    try { [1].map(func(int x): int { sys.exit(54); return x; }); } catch (Error e) { io.println("caught"); }
}

export func main(list<string> args): int {
    match (args[0]) {
        case "map" => [1].map(func(int x): int { sys.exit(51); return x; });
        case "json" => io.println(json.stringify(Serializes()));
        case "sort" => [2, 1].sort(func(int a, int b): int { sys.exit(53); return 0; });
        case "cross" => [1].map(callbackdonor.exiting);
        case "caught" => caught();
        default => io.println("unknown");
    }
    io.println("continued");
    return 0;
}
`

func TestSysExitEndsProgramFromNativeCallbacks(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"main.gb":          sysExitNativeCallbackProgram,
		"callbackdonor.gb": "module callbackdonor;\nimport sys;\nexport func exiting(int x): int { sys.exit(55); return x; }\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(dir, "app")
	if built, err := exec.Command(bin, "build", "--entry", "main", "--out", app, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	tmp := t.TempDir()
	mainFile := filepath.Join(dir, "main.gb")
	for name, want := range map[string]int{"map": 51, "json": 52, "sort": 53, "caught": 54, "cross": 55} {
		for _, lane := range [][]string{
			{bin, "run", mainFile, name},
			{bin, "run", mainFile, name},
			{bin, "run", "--disable-vm", mainFile, name},
			{app, name},
		} {
			cmd := exec.Command(lane[0], lane[1:]...)
			cmd.Dir = dir
			cmd.Env = tmpenv.With(os.Environ(), tmp)
			out, err := cmd.CombinedOutput()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != want || len(out) != 0 {
				t.Errorf("%s %v: %v, want exit %d; output %q", name, lane[1:], err, want, out)
			}
		}
	}
}
