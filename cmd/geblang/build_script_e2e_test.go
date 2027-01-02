package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const argsScript = `import io;
import sys;
import helper;
func main(): void { io.println("main ran"); }
class Point { int x = 2; }
let args = sys.args();
io.println("${args} ${helper.twice(Point().x)} ${typeof(Point())}");
main();
if (args.length() > 1) { sys.exit(4); }
`

func TestBuild_ScriptWithoutMain_RunsAsGeblangRunDoes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "my-script.gb"), argsScript)
	writeFile(t, filepath.Join(dir, "helper.gb"), "module helper;\nexport func twice(int n): int { return n * 2; }\n")
	out := filepath.Join(t.TempDir(), "app"+executableSuffix())
	if text, err := exec.Command(bin, "build", "--entry", "my-script", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	for _, args := range [][]string{{}, {"--help"}, {"--version", "x"}} {
		want, wantErr := exec.Command(bin, append([]string{filepath.Join(dir, "my-script.gb")}, args...)...).CombinedOutput()

		got, gotErr := exec.Command(out, args...).CombinedOutput()

		if !bytes.Contains(want, []byte("main ran")) || !bytes.Equal(got, want) || exitStatus(gotErr) != exitStatus(wantErr) {
			t.Errorf("%v: built program printed (exit %d)\n%s\nwant (exit %d)\n%s", args, exitStatus(gotErr), got, exitStatus(wantErr), want)
		}
	}
	if text, err := exec.Command(out, "--geblang-help").CombinedOutput(); err != nil || !strings.Contains(string(text), "go to the application") {
		t.Errorf("--geblang-help: %v\n%s", err, text)
	}
}

func TestBuild_EntryThatRunsNothing_IsRefused(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	cases := map[string]struct{ source, want string }{
		"library":           {"module app;\nimport io;\nlet cache = io.stdout();\nexport const LIMIT = 3;\nexport func help(): int { return LIMIT; }\n", "does not export a main function"},
		"declarations only": {"class A {}\nlet size = 3;\nfunc f(): int { return size; }\n", "does not export a main function"},
		"main not exported": {"import io;\nfunc main(): void { io.println(\"hi\"); }\n", "export func main"},
		"wrong main":        {"import io;\nexport func main(int n): void {}\nio.println(\"hi\");\n", "unsupported parameter"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "app.gb"), c.source)

			text, err := exec.Command(bin, "build", "--entry", "app", "--out", filepath.Join(dir, "app"), dir).CombinedOutput()

			if err == nil || !strings.Contains(string(text), c.want) {
				t.Errorf("%v\n%s", err, text)
			}
		})
	}
}

func TestBuild_EntryNamedLikeALibraryModule_RunsTheUsersFile(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	script := "import io;\nimport sys;\nimport json;\nimport strings;\nimport archive;\nimport near;\nfunc fail(): void { throw ValueError(\"x\"); }\nio.println(json.stringify([near.name(), embed(\"note.txt\")]) + \"${archive.zipWrite([]).length()}\");\ntry { fail(); } catch (ValueError e) { io.println(e.stackTrace().first().toString()); }\n"
	for _, entry := range []string{"json", "strings", "archive"} {
		t.Run(entry, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, entry+".gb"), script)
			writeFile(t, filepath.Join(dir, "near.gb"), "module near;\nexport func name(): string { return \"near\"; }\n")
			writeFile(t, filepath.Join(dir, "note.txt"), "a note")
			out := filepath.Join(t.TempDir(), "app"+executableSuffix())
			want, wantErr := exec.Command(bin, filepath.Join(dir, entry+".gb"), "a").CombinedOutput()
			if text, err := exec.Command(bin, "build", "--entry", entry, "--out", out, dir).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, text)
			}

			got, gotErr := exec.Command(out, "a").CombinedOutput()

			if !bytes.Contains(want, []byte("near")) || !bytes.Equal(got, want) || exitStatus(gotErr) != exitStatus(wantErr) {
				t.Errorf("exit %d\n%s\nwant exit %d\n%s", exitStatus(gotErr), got, exitStatus(wantErr), want)
			}
		})
	}
}

func TestBuild_ModuleDeclaringALibraryName_IsRefused(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "archive.gb"), "module archive;\nexport func main(): void {}\n")

	text, err := exec.Command(bin, "build", "--entry", "archive", "--out", filepath.Join(dir, "app"), dir).CombinedOutput()

	if err == nil || !strings.Contains(string(text), "module archive shadows a reserved built-in module name; rename it") {
		t.Errorf("%v\n%s", err, text)
	}
}
