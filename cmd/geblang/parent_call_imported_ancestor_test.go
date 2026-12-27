package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParentCallsBelowAnImportedClassRunTheOverloadThatFits(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	for name, call := range map[string]string{
		"positional": "parent.k(v)",
		"named":      "parent.k(a: v)",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "main.gb")
			for path, text := range map[string]string{
				filepath.Join(dir, "older.gb"): `module older;
export class Old { func k(int a): string { return "old int"; } }
`,
				source: `import io;
import older;
class Mid extends older.Old {
    func k(float a): string { return "mid float"; }
    func k(bool a): string { return "mid bool"; }
}
class Low extends Mid { func go(any v): string { return ` + call + `; } }
io.println(Low().go(1));
io.println(Low().go(true));
`,
			} {
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			output, err := exec.Command(bin, "run", source).CombinedOutput()

			if want := "old int\nmid bool\n"; err != nil || string(output) != want {
				t.Fatalf("output %q, error %v, want %q", output, err, want)
			}
		})
	}
}
