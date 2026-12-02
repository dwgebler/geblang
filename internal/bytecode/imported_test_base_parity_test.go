package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportedTestBaseCallableAssertionsParity(t *testing.T) {
	dir := t.TempDir()
	modules := map[string]string{
		"base_donor": `module base_donor;
import test;
export class Base extends test.Test {}
`,
		"mid_donor": `module mid_donor;
import base_donor;
export class Mid extends base_donor.Base {}
`,
	}
	for name, src := range modules {
		if err := os.WriteFile(filepath.Join(dir, name+".gb"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import test;
import base_donor as donor;
import mid_donor;

class T extends donor.Base {
    @test
    func throws(): void { this.assertThrows(func(): void { throw ValueError("vexed"); }, "vex"); }
    @test
    func throwsOf(): void { this.assertThrowsOf(func(): void { throw ValueError("v"); }, "ValueError", "v"); }
    @test
    func notThrowing(): void { this.assertThrows(func(): void { }); }
}

class Deep extends mid_donor.Mid {
    @test
    func throws(): void { this.assertThrows(func(): void { throw ValueError("v"); }); }
}

let r = test.run(T);
io.println("${r["passed"]}/${r["failed"]}");
let d = test.run(Deep);
io.println("${d["passed"]}/${d["failed"]}");
`)
	want := "2/1\n1/0\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
