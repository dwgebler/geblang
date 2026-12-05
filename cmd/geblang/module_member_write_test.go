package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnknownModuleMemberWritesReportLikeReadsOnBothBackends(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	cases := map[string]struct{ body, want string }{
		"read":            {"import io;\nimport donor;\nio.println(donor.nope);\n", "line 3:18: donor has no exported member nope"},
		"write":           {"import donor;\ndonor.nope = 1;\n", "line 2:7: donor has no exported member nope"},
		"compound":        {"import donor as d;\nd.nope += 1;\n", "line 2:3: donor has no exported member nope"},
		"increment":       {"import donor;\nfunc f(): void { donor.nope++; }\n", "line 2:24: donor has no exported member nope"},
		"native_compound": {"import math;\nclass C { func m(): void { math.nope -= 1; } }\n", "line 2:33: math has no exported member nope"},
		"native_write":    {"import math;\nlet g = func(): void { math.nope = 1; };\n", "line 2:29: math has no exported member nope"},
		"known_write":     {"import donor;\ndonor.count = 2;\n", "line 2:1: 'donor' is a module, not a value"},
		"known_native":    {"import math;\nmath.abs += 1;\n", "line 2:1: 'math' is a module, not a value"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "donor.gb"), []byte("module donor;\nexport let count = 0;\n"), 0644)
			mainPath := filepath.Join(dir, "main.gb")
			os.WriteFile(mainPath, []byte(tc.body), 0644)
			for run := 0; run < 2; run++ {
				vm, eval, vmErr, evalErr := runBothBackends(t, bin, mainPath)
				if vmErr == nil || evalErr == nil {
					t.Fatalf("run %d: expected both backends to fail: vm=%q eval=%q", run, vm, eval)
				}
				if !strings.Contains(vm, tc.want) || !strings.Contains(eval, tc.want) {
					t.Fatalf("run %d: want %q\nvm:   %q\neval: %q", run, tc.want, vm, eval)
				}
			}
			out, err := exec.Command(bin, "check", mainPath).CombinedOutput()
			if err == nil || strings.Count(string(out), "error[") != 1 || !strings.Contains(string(out), tc.want[strings.Index(tc.want, ": ")+2:]) {
				t.Fatalf("check: want one %q error, got %v:\n%s", tc.want, err, out)
			}
		})
	}
}

func TestUnknownModuleMemberWriteInImportedModuleFailsEverywhere(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "donor.gb"), []byte("module donor;\nexport let count = 0;\n"), 0644)
	os.WriteFile(filepath.Join(dir, "bad.gb"), []byte("module bad;\nimport donor;\nexport func f(): void { donor.nope += 1; }\n"), 0644)
	os.WriteFile(filepath.Join(dir, "main.gb"), []byte("module main;\nimport bad;\nexport func main(): void { bad.f(); }\n"), 0644)
	scriptPath := filepath.Join(dir, "script.gb")
	os.WriteFile(scriptPath, []byte("import io;\nimport bad;\nbad.f();\nio.println(\"ran\");\n"), 0644)
	const want = "donor has no exported member nope"
	for run := 0; run < 2; run++ {
		vm, eval, vmErr, evalErr := runBothBackends(t, bin, scriptPath)
		if vmErr == nil || evalErr == nil || !strings.Contains(vm, want) || !strings.Contains(eval, want) {
			t.Fatalf("run %d: want %q from both backends\nvm:   %q\neval: %q", run, want, vm, eval)
		}
	}
	out, err := exec.Command(bin, "build", "--entry", "main", "--out", filepath.Join(dir, "app"), dir).CombinedOutput()
	if err == nil || !strings.Contains(string(out), want) {
		t.Fatalf("build: want %q, got %v:\n%s", want, err, out)
	}
}
