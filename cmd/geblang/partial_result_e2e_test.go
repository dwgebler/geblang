package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPartialCallResultAssignmentsCheckedOnCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
export func maybe(int a = 0): ?int { return null; }
`
	app := `module app;
import io;
import donor;

func attempt(string label, callable body): void {
    try {
        body();
        io.println("${label}: accepted");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}

export func main(list<string> args): void {
    int y = 2;
    attempt("imported", func(): void { y = donor.maybe(a: 1); });
    io.println(y);
}
`
	want := `imported: type error: cannot assign null to int
2
`
	for _, lane := range runCloneLanes(t, donor, app) {
		if lane.got != want {
			t.Fatalf("%s:\n%s\nwant:\n%s", lane.name, lane.got, want)
		}
	}
}

func TestNamedPartialCallResultsRejectedOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: partialnamed\nversion: 0.0.1\n",
		"locals.gb": `module locals;
import io;

func local(int a = 0): ?int { return null; }

export func main(list<string> args): void {
    int y = 2;
    y = local(a: 1);
    io.println(y);
}
`,
		"unions.gb": `module unions;
import io;

type IntOrStr = int | string;

func mixed(int a = 0): IntOrStr { return "s"; }

export func main(list<string> args): void {
    int y = 2;
    y = mixed(a: 1);
    io.println(y);
}
`,
	})
	cases := []struct {
		module string
		run    string
		build  string
	}{
		{"locals", "locals.gb:8:9: cannot assign ?int to int y", "locals.gb:8:9: error[semantic]: cannot assign ?int to int y"},
		{"unions", "unions.gb:10:9: cannot assign int | string to int y", "unions.gb:10:9: error[semantic]: cannot assign int | string to int y"},
	}
	fail := func(want string, args ...string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("%v: expected a static error, got success:\n%s", args, out)
		}
		if !strings.Contains(string(out), want) {
			t.Fatalf("%v: missing %q in:\n%s", args, want, out)
		}
	}
	for _, tc := range cases {
		fail(tc.run, "-m", tc.module)
		fail(tc.run, "-m", tc.module)
		fail(tc.run, "--disable-vm", "-m", tc.module)
		out := filepath.Join(dir, "built-"+tc.module)
		fail(tc.build, "build", "--entry", tc.module, "--out", out, dir)
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatalf("%s: failed build left a binary (stat err %v)", tc.module, err)
		}
	}
}
