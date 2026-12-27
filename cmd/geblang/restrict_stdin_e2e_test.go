package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const stdinProgram = `module app;
import cli;
import io;
import streams;
import sys;

func report(string label, callable body): void {
    try { io.println("${label}: ${body()}"); } catch (PermissionError e) { io.println("${label}: denied"); } catch (Error e) { io.println("${label}: refused"); }
}

export func main(): void {
    report("stdinReadLine", func(): any { return io.stdinReadLine(); });
    report("readLine", func(): any { return io.readLine(io.stdin()); });
    report("streams", func(): any { return streams.stdin().readLine(); });
    report("cli.readLine", func(): any { return cli.readLine(); });
    report("prompt", func(): any { return cli.prompt("> "); });
    report("promptInt", func(): any { return cli.promptInt("> "); });
    report("promptDecimal", func(): any { return cli.promptDecimal("> "); });
    report("confirm", func(): any { return cli.confirm("> "); });
    report("choose", func(): any { return cli.choose("> ", ["a", "b"]); });
    report("multiChoose", func(): any { return cli.multiChoose("> ", ["a", "b"]); });
    report("password", func(): any { return cli.password("> "); });
    report("secret", func(): any { return cli.secret("> "); });
    report("readLines", func(): any { return io.readLines(io.stdin()); });
    report("stdinReadAll", func(): any { return io.stdinReadAll(); });

    for (forged in [0, 1, 3, "0", "stdin", "/dev/stdin", "secret.txt", {"handle": 0}, {"kind": "IOStream", "id": 0}, [0], null]) {
        for (f in [io.readLine, io.readLines, io.readAll, io.read]) {
            report("forged", func(): any { return f(forged); });
        }
    }
    report("open", func(): any { return io.open("secret.txt", "r"); });
    report("readText", func(): any { return io.readText("/dev/stdin"); });
    report("exists", func(): any { return io.exists("secret.txt"); });
    report("redirectStdin", func(): any { return io.redirectStdin(io.memory("x")); });
    report("redirectStdout", func(): any { return io.redirectStdout(io.memory("x")); });
    report("withStdin", func(): any { return io.withStdin("x", func(): any { return 1; }); });
    report("withContext", func(): any { return cli.withContext({}, func(): any { return 1; }); });
    report("embed or env", func(): any { return sys.getenv("HOME"); });
}
`

const stdinInput = "one\ntwo\nthree\nfour\nfive\n6\n7.5\ny\n2\n1\npw\nsecret\nrest\nmore\n"

func TestStdinGrantReadsStandardInputAndNothingElse(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"geblang.yaml": "name: app\n", "app.gb": stdinProgram, "secret.txt": "TOP SECRET", "input": stdinInput})
	bin := buildGeblangBinary(t, false)
	run := func(program string, args ...string) (string, int) {
		input, err := os.Open(filepath.Join(dir, "input"))
		if err != nil {
			t.Fatal(err)
		}
		defer input.Close()
		stdout, stderr, code := runBounded(t, dir, input, program, args...)
		return stdout + stderr, code
	}
	built := filepath.Join(dir, "app.bin")
	if out, code := run(bin, "build", "--entry", "app", "--out", built, "--restrict", "pure", "--grant", "stdin", "."); code != 0 {
		t.Fatalf("build: %s", out)
	}
	const reads = "stdinReadLine: one\nreadLine: two\nstreams: three\ncli.readLine: four\n> prompt: five\n> promptInt: 6\n> promptDecimal: 7.5\n"
	const rest = "readLines: [\"rest\", \"more\"]\nstdinReadAll: \n"
	host := "open: denied\nreadText: denied\nexists: denied\nredirectStdin: denied\nredirectStdout: denied\nwithStdin: denied\nwithContext: denied\nembed or env: denied\n"
	want := rest + strings.Repeat("forged: refused\n", 44) + host

	vm, vmCode := run(bin, "--vm-strict", "--restrict", "pure", "--grant", "stdin", "app.gb")
	eval, _ := run(bin, "--disable-vm", "--restrict", "pure", "--grant", "stdin", "app.gb")
	binary, _ := run(built)
	pure, _ := run(bin, "--restrict", "pure", "app.gb")
	files, _ := run(bin, "--restrict", "pure", "--grant", "fs", "app.gb")

	if vmCode != 0 || !strings.HasPrefix(vm, reads) || !strings.HasSuffix(vm, want) || strings.Count(vm, "denied") != 8 {
		t.Fatalf("exit %d:\n%s\nwant it to start with\n%s\nand end with\n%s", vmCode, vm, reads, want)
	}
	if eval != vm || binary != vm {
		t.Fatalf("evaluator:\n%s\nbinary:\n%s\nVM:\n%s", eval, binary, vm)
	}
	if strings.Contains(pure, "one") || strings.Count(pure, "denied") < 22 {
		t.Fatalf("standard input without the grant:\n%s", pure)
	}
	if !strings.HasPrefix(files, reads) || !strings.Contains(files, rest) || !strings.Contains(files, "exists: true\n") {
		t.Fatalf("fs no longer covers standard input:\n%s", files)
	}
}

func TestStdinGrantIsDroppedLikeTheOthers(t *testing.T) {
	isolatedBytecodeCache(t)
	const program = "module app;\nimport io;\nexport func main(): void { try { io.println(io.stdinReadLine()); } catch (PermissionError e) { io.println(e.message); } }\n"
	const denied = "io.stdinReadLine" + denialSuffix
	const warning = "warning: ignoring the restricted mode grants (stdin): "
	open := writeProject(t, map[string]string{"geblang.yaml": "name: app\n", "app.gb": program})
	manifest := writeProject(t, map[string]string{"geblang.yaml": "name: app\nrestrict: {preset: pure}\n", "app.gb": program})
	flags := []string{"run", "--restrict", "pure", "--grant", "stdin", "app.gb"}
	built := filepath.Join(open, "app.bin")
	if out, code := runCLI(t, open, nil, "build", "--entry", "app", "--out", built, "--restrict", "pure", "--grant", "stdin", "."); code != 0 {
		t.Fatalf("build: %s", out)
	}

	byManifest, _ := runCLI(t, manifest, nil, flags...)
	byEnv, _ := runCLI(t, open, []string{"GEBLANG_RESTRICT=pure"}, flags...)
	builtByEnv, _ := runBinary(t, built, open, []string{"GEBLANG_RESTRICT=pure"})

	for name, out := range map[string]string{"manifest": byManifest, "environment": byEnv, "built binary": builtByEnv} {
		if !strings.HasPrefix(out, warning) || !strings.HasSuffix(out, denied) {
			t.Fatalf("%s: got %q, want %q and then %q", name, out, warning, denied)
		}
	}
}

func TestGrantedStdinStillEndsAtTheTimeLimit(t *testing.T) {
	isolatedBytecodeCache(t)
	for _, call := range []string{"io.stdinReadLine()", "io.stdinReadAll()", "io.readLine(io.stdin())", "cli.prompt(\"> \")"} {
		dir := writeProject(t, map[string]string{"app.gb": "import cli;\nimport io;\ntry { " + call + "; } finally { io.println(\"finally\"); }\n"})
		for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
			read, write, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}

			stdout, stderr, code := runBounded(t, dir, read, buildGeblangBinary(t, false), runtimeFlag, "--restrict", "pure", "--grant", "stdin", "--max-time", "300ms", "app.gb")
			read.Close()
			write.Close()

			if code != 120 || !strings.HasSuffix(stderr, "geblang: time limit exceeded (300ms)\n") || strings.Contains(stdout, "finally") {
				t.Fatalf("%s %s: exit %d, %q %q", call, runtimeFlag, code, stdout, stderr)
			}
		}
	}
}
