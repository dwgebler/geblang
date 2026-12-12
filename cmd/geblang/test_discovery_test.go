package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const discoveryLibrary = `module suites;
import test;
export class SharedSuite extends test.Test {
    @test
    func sharedFirst(): void {}
    @test
    func sharedSecond(): void {}
}
`

const discoveryTestFile = `import test;
import suites as s;
from suites import SharedSuite;
class LocalBase extends test.Test {
    @test
    func baseCase(): void {}
}
class Child extends LocalBase {
    @test
    func childCase(): void {}
}
class Aliased extends s.SharedSuite {
    @test
    func aliasedCase(): void {}
}
class ViaFrom extends SharedSuite {}
class Plain {}
class NotATest extends Plain {
    @test
    func never(): void {}
}
`

const localTestNameFile = `import test;
class Test {}
class Shadowed extends Test {
    @test
    func never(): void {}
}
class Real extends test.Test {
    @test
    func runs(): void {}
}
`

func TestRunnerIgnoresALocalClassNamedTest(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeTestCorpus(t, map[string]string{"shadow_test.gb": localTestNameFile})
	out, err := exec.Command(bin, "test", "--verbose", dir).CombinedOutput()
	text := string(out)
	if err != nil || strings.Contains(text, "Shadowed") || !strings.Contains(text, "total=1 failed=0 passed=1") {
		t.Fatalf("want only Real to run (err %v):\n%s", err, text)
	}
}

func TestRunnerDiscoversEveryTestDescendant(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeTestCorpus(t, map[string]string{"suites.gb": discoveryLibrary, "discovery_test.gb": discoveryTestFile})
	want := []string{
		"LocalBase\n  PASS baseCase\n",
		"Child\n  PASS childCase\n  PASS baseCase\n",
		"Aliased\n  PASS aliasedCase\n  PASS sharedFirst\n  PASS sharedSecond\n",
		"ViaFrom\n  PASS sharedFirst\n  PASS sharedSecond\n",
	}
	for _, runtimeName := range []string{"vm", "evaluator"} {
		out, err := exec.Command(bin, "test", "--runtime", runtimeName, "--verbose", dir).CombinedOutput()
		text := string(out)
		if err != nil {
			t.Fatalf("%s: %v\n%s", runtimeName, err, text)
		}
		for _, block := range want {
			if !strings.Contains(text, block) {
				t.Errorf("%s: missing %q in:\n%s", runtimeName, block, text)
			}
		}
		if strings.Contains(text, "never") || strings.Contains(text, "NotATest") {
			t.Errorf("%s: ran a class that does not extend test.Test:\n%s", runtimeName, text)
		}
		if !strings.Contains(text, "total=8 failed=0 passed=8") {
			t.Errorf("%s: want 8 passing tests:\n%s", runtimeName, text)
		}
	}
}

const exportedTestFile = `import test;
import suites as s;
export class ExportedDirect extends test.Test {
    @test
    func direct(): void {}
}
class LocalBase extends test.Test {
    @test
    func baseCase(): void {}
}
export class ExportedChild extends LocalBase {
    @test
    func childCase(): void {}
}
export class ExportedShared extends s.SharedSuite {}
`

func TestRunnerRunsExportedTestClasses(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeTestCorpus(t, map[string]string{"suites.gb": discoveryLibrary, "exported_test.gb": exportedTestFile})
	want := []string{
		"ExportedDirect\n  PASS direct\n",
		"ExportedChild\n  PASS childCase\n  PASS baseCase\n",
		"ExportedShared\n  PASS sharedFirst\n  PASS sharedSecond\n",
	}
	for _, runtimeName := range []string{"vm", "evaluator"} {
		for _, pass := range []string{"first", "cached"} {
			out, err := exec.Command(bin, "test", "--runtime", runtimeName, "--verbose", dir).CombinedOutput()
			text := string(out)
			if err != nil {
				t.Fatalf("%s %s run: %v\n%s", runtimeName, pass, err, text)
			}
			for _, block := range want {
				if !strings.Contains(text, block) {
					t.Errorf("%s %s run: missing %q in:\n%s", runtimeName, pass, block, text)
				}
			}
			if !strings.Contains(text, "total=6 failed=0 passed=6") {
				t.Errorf("%s %s run: want 6 passing tests:\n%s", runtimeName, pass, text)
			}
		}
	}
}

func TestRunnerRunsExportedClassesInLanguageCorpus(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	files := map[string]string{}
	for _, name := range []string{"test_exported_class_test.gb", "test_exported_class_donor.gb"} {
		content, err := os.ReadFile(filepath.Join("..", "..", "tests", "stdlib", name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(content)
	}
	dir := writeTestCorpus(t, files)
	for _, runtimeName := range []string{"vm", "evaluator"} {
		for _, pass := range []string{"first", "cached"} {
			out, err := exec.Command(bin, "test", "--runtime", runtimeName, dir).CombinedOutput()
			text := string(out)
			if err != nil {
				t.Fatalf("%s %s run: %v\n%s", runtimeName, pass, err, text)
			}
			if !strings.Contains(text, "total=3 failed=0 passed=3") {
				t.Errorf("%s %s run: want 3 passing tests:\n%s", runtimeName, pass, text)
			}
		}
	}
}
