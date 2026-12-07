package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestModuleFlagAcceptsEveryMainForm(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: mainforms\nversion: 0.0.1\n",
		"bare.gb": `module bare;
import io;
export func main() {
    io.println("bare");
}
`,
		"code.gb": `module code;
import io;
export func main(): int {
    io.println("code");
    return 4;
}
`,
		"withargs.gb": `module withargs;
import io;
export func main(list<string> argv): int {
    io.println("args ${argv}");
    return 5;
}
`,
		"voidargs.gb": `module voidargs;
import io;
export func main(list<string> argv): void {
    io.println("voidargs ${argv}");
}
`,
	})
	run := func(wantCode int, path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		code := 0
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		if code != wantCode {
			t.Fatalf("run %s %v: exit %d, want %d\n%s", path, args, code, wantCode, out)
		}
		return string(out)
	}
	cases := []struct {
		module string
		code   int
		want   string
	}{
		{"bare", 0, "bare\n"},
		{"code", 4, "code\n"},
		{"withargs", 5, "args [\"x\", \"y\"]\n"},
		{"voidargs", 0, "voidargs [\"x\", \"y\"]\n"},
	}
	for _, tc := range cases {
		lanes := [][]string{
			{"-m", tc.module, "x", "y"},
			{"-m", tc.module, "x", "y"},
			{"--disable-vm", "-m", tc.module, "x", "y"},
			{"run", "-m", tc.module, "x", "y"},
			{tc.module + ".gb", "x", "y"},
		}
		for _, args := range lanes {
			if got := run(tc.code, bin, args...); got != tc.want {
				t.Fatalf("%v: got %q, want %q", args, got, tc.want)
			}
		}
		out := filepath.Join(dir, "built-"+tc.module)
		if built, err := exec.Command(bin, "build", "--entry", tc.module, "--out", out, dir).CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", tc.module, err, built)
		}
		for _, lane := range []string{"built", "built repeated"} {
			if got := run(tc.code, out, "x", "y"); got != tc.want {
				t.Fatalf("%s %s: got %q, want %q", tc.module, lane, got, tc.want)
			}
		}
	}
}
