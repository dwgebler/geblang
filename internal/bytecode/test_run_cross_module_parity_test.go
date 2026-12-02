package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityTestRunAcceptsCrossModuleClassesInDeclarationOrder(t *testing.T) {
	dir := t.TempDir()
	library := `module suites;
import io;
import test;
export class Shared extends test.Test {
    @test
    func zeta(): void { io.println("shared.zeta"); }
    @test
    func alpha(): void { this.assertEquals(1, 2); }
}
`
	if err := os.WriteFile(filepath.Join(dir, "suites.gb"), []byte(library), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import test;
import suites;
class Local extends suites.Shared {
    @test
    func omega(): void { io.println("local.omega"); }
    @test
    func beta(): void { io.println("local.beta"); }
}
let imported = test.run(suites.Shared);
io.println([imported["passed"], imported["failed"]]);
let local = test.run(Local);
io.println([local["passed"], local["failed"]]);
`)
	want := "shared.zeta\n[1, 1]\nlocal.omega\nlocal.beta\nshared.zeta\n[3, 1]\n"
	if ev != want || vm != want {
		t.Fatalf("cross-module test.run:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityTestRunCallsHooksInheritedAcrossModules(t *testing.T) {
	dir := t.TempDir()
	library := `module hookbase;
import io;
import test;
export class HookBase extends test.Test {
    func setupClass(): void { io.println("setupClass"); }
    func teardownClass(): void { io.println("teardownClass"); }
    func setup(): void { io.println("setup"); }
    func teardown(): void { io.println("teardown"); }
}
export class MidBase extends HookBase {}
`
	if err := os.WriteFile(filepath.Join(dir, "hookbase.gb"), []byte(library), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import test;
import hookbase;
class Direct extends hookbase.HookBase {
    @test
    func one(): void { io.println("direct.one"); }
}
class Indirect extends hookbase.MidBase {
    @test
    func two(): void { io.println("indirect.two"); }
}
io.println(test.run(Direct)["passed"]);
io.println(test.run(Indirect)["passed"]);
`)
	want := "setupClass\nsetup\ndirect.one\nteardown\nteardownClass\n1\nsetupClass\nsetup\nindirect.two\nteardown\nteardownClass\n1\n"
	if ev != want || vm != want {
		t.Fatalf("cross-module hooks:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
