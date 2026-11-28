package main

import (
	"os/exec"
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
