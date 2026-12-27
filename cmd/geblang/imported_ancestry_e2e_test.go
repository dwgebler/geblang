package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func ancestryProject(t *testing.T, entry string) string {
	t.Helper()
	project := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: ancestryapp\nversion: 0.0.0\n",
		"base.gb": `module base;
export interface Named { func name(): string; }
export class Animal implements Named { func name(): string { return "animal"; } }
export class Rock {}
export class Failure extends ValueError { func Failure(string m) { parent(m); } }
`,
		"mid.gb": `module mid;
import base as b;
export class Dog extends b.Animal { func name(): string { return "dog"; } }
export class Animal {}
`,
		"app.gb": entry,
	} {
		if err := os.WriteFile(filepath.Join(project, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

func TestImportedSubclassArgumentsAcrossCachedAndBuiltExecution(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	project := ancestryProject(t, `module app;
import io;
import base;
import mid;
class Kennel {
    base.Animal kept;
    func Kennel(base.Animal kept) { this.kept = kept; }
}
class Local extends mid.Dog {}
func dog(): mid.Dog { return mid.Dog(); }
func local(): Local { return Local(); }
func failure(): base.Failure { return base.Failure("bad"); }
func greet(base.Named n): string { return n.name(); }
func explain(Error e): string { return e.message; }
export func main(): void {
    io.println(greet(dog()));
    io.println(greet(local()));
    io.println(Kennel(dog()).kept.name());
    io.println(explain(failure()));
    base.Animal animal = local();
    io.println(animal.name());
}
`)
	if err := os.WriteFile(filepath.Join(project, "runner.gb"), []byte("import app;\napp.main();\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "dog\ndog\ndog\nbad\ndog\n"
	run := func(path string, args ...string) {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = project
		if output, err := cmd.CombinedOutput(); err != nil || string(output) != want {
			t.Fatalf("%v: %v\noutput %q, want %q", cmd.Args, err, output, want)
		}
	}

	run(bin, "run", "runner.gb")
	if cached, err := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc")); err != nil || len(cached) == 0 {
		t.Fatalf("expected cached bytecode: %v, files %v", err, cached)
	}
	run(bin, "run", "runner.gb")
	run(bin, "--disable-vm", "runner.gb")
	executable := filepath.Join(project, "ancestry-app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = project
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	run(executable)
}

func TestUnrelatedImportedClassesRefusedBeforeRunning(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	const prelude = `import io;
import base;
import mid;
class Local {}
io.println("started");
`
	for name, tc := range map[string]struct{ source, want string }{
		"imported class":   {`func h(): base.Rock { return base.Rock(); } func c(base.Animal a): int { return 1; } c(h());`, "c expects base.Animal for parameter 'a', got base.Rock"},
		"other module":     {`func h(): mid.Animal { return mid.Animal(); } func c(base.Animal a): int { return 1; } c(h());`, "c expects base.Animal for parameter 'a', got mid.Animal"},
		"parent as child":  {`func h(): base.Animal { return base.Animal(); } func c(mid.Dog a): int { return 1; } c(h());`, "c expects mid.Dog for parameter 'a', got base.Animal"},
		"interface":        {`func h(): base.Rock { return base.Rock(); } func c(base.Named a): int { return 1; } c(h());`, "c expects base.Named for parameter 'a', got base.Rock"},
		"built-in error":   {`func h(): mid.Dog { return mid.Dog(); } func c(Error a): int { return 1; } c(h());`, "c expects Error for parameter 'a', got mid.Dog"},
		"local class":      {`func h(): Local { return Local(); } func c(base.Animal a): int { return 1; } c(h());`, "c expects base.Animal for parameter 'a', got Local"},
		"local parameter":  {`func h(): mid.Dog { return mid.Dog(); } func c(Local a): int { return 1; } c(h());`, "c expects Local for parameter 'a', got mid.Dog"},
		"primitive":        {`func h(): int { return 1; } func c(base.Animal a): int { return 1; } c(h());`, "c expects base.Animal for parameter 'a', got int"},
		"collection":       {`func h(): list<int> { return [1]; } func c(base.Animal a): int { return 1; } c(h());`, "c expects base.Animal for parameter 'a', got list"},
		"wrong return":     {`func h(): base.Rock { return base.Rock(); } base.Animal a = h();`, "no matching overload for h returning base.Animal"},
		"return overloads": {`func h(int n): base.Rock { return base.Rock(); } func h(string s): mid.Animal { return mid.Animal(); } base.Animal a = h(1);`, "no matching overload for h"},
	} {
		t.Run(name, func(t *testing.T) {
			project := ancestryProject(t, prelude+tc.source+"\n")
			for _, args := range [][]string{{"run", "app.gb"}, {"--disable-vm", "app.gb"}, {"check", "app.gb"}} {
				cmd := exec.Command(bin, args...)
				cmd.Dir = project
				output, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(output), tc.want) || strings.Contains(string(output), "started") {
					t.Fatalf("%v: %v\noutput %q, want a refusal before running containing %q", args, err, output, tc.want)
				}
			}
		})
	}
}
