package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunIsSilentAboutAMethodOnlyASubclassDefines(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	file := filepath.Join(t.TempDir(), "main.gb")
	source := "import io;\nclass Base { func go(): void { this.step(); } }\nclass Sub extends Base { func step(): void { io.println(\"sub\"); } }\nSub().go();\n"
	if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, runtime := range [][]string{{"run", file}, {"run", "--disable-vm", file}} {
		out, err := exec.Command(bin, runtime...).CombinedOutput()

		if err != nil || string(out) != "sub\n" {
			t.Fatalf("%v: %v, output %q", runtime, err, out)
		}
	}
	out, err := exec.Command(bin, "check", file).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "warning[semantic]: Base has no method step") {
		t.Fatalf("check: %v, output %q", err, out)
	}
	if out, err := exec.Command(bin, "check", "--strict", file).CombinedOutput(); err == nil {
		t.Fatalf("check --strict passed: %q", out)
	}
}

func TestRunReachesAnUnknownNativeMethodThatCheckRejects(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"lib.gb":  "module lib;\nimport datetime;\nexport func bad(): void { datetime.Instant.nowhere(); }\n",
		"main.gb": "import io;\nimport db;\nimport http;\nimport re;\nimport lib;\nfrom process import Result;\nfunc f(Result r): void { r.nowhere(); }\nfunc caught(callable run): void {\n    try { run(); } catch (Error e) { io.println(\"caught\"); }\n}\ncaught(func(): void { lib.bad(); });\ncaught(func(): void { db.Connection(\"sqlite\", \":memory:\").nowhere(); });\ncaught(func(): void { re.compile(\"a\").nowhere(); });\ncaught(func(): void { http.Client().nowhere(); });\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	main := filepath.Join(dir, "main.gb")

	for _, runtime := range [][]string{{"run", main}, {"run", main}, {"run", "--disable-vm", main}} {
		out, err := exec.Command(bin, runtime...).CombinedOutput()

		if err != nil || string(out) != strings.Repeat("caught\n", 4) {
			t.Fatalf("%v: %v, output %q", runtime, err, out)
		}
	}
	for file, want := range map[string]int{"main.gb": 4, "lib.gb": 1} {
		out, err := exec.Command(bin, "check", filepath.Join(dir, file)).CombinedOutput()
		if err == nil || strings.Count(string(out), "has no method nowhere") != want {
			t.Fatalf("check %s: %v, output %q", file, err, out)
		}
	}
}
