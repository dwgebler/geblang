package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityTestRunMethodAndNameFilters(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	donor := `module filter_donor;
import io;
import test;
export class BaseCase extends test.Test {
    @test func inheritedCheck(): void { this.assertTrue(true); }
}
export class ModuleCase extends test.Test {
    func setupClass(): void { io.println("module setup"); }
    @test func remoteLogin(): void { this.assertTrue(true); }
}
`
	if err := os.WriteFile(filepath.Join(dir, "filter_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import test;
import filter_donor;

class UserTest extends filter_donor.BaseCase {
    func setupClass(): void { io.println("user setup"); }
    @test func loginWorks(): void { this.assertTrue(true); }
    @test func logoutWorks(): void { this.assertTrue(true); }
}

func names(dict<string, any> result): string {
    string out = "${result["total"]}:";
    for (c in result["tests"] as list<any>) {
        out = out + " " + ((c as dict<string, any>)["name"] as string);
    }
    return out;
}

io.println(names(test.run(UserTest, {"methods": ["LOG*"]})));
io.println(names(test.run(UserTest, {"filter": ["user*.*out*"]})));
io.println(names(test.run(UserTest, {"filter": ["inherited*"]})));
io.println(names(test.run(UserTest, {"filter": ["usertest"], "methods": ["*in*"]})));
io.println(names(test.run(UserTest, {"filter": ["other*"]})));
io.println(names(test.run(filter_donor.ModuleCase, {"filter": ["*.remote*"]})));
io.println(names(test.run(filter_donor.ModuleCase, {"methods": ["nothing"]})));
try {
    test.run(UserTest, {"methods": ["["]});
} catch (Error e) {
    io.println(e.message);
}
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	want := `user setup
2: loginWorks logoutWorks
user setup
1: logoutWorks
user setup
1: inheritedCheck
user setup
2: loginWorks inheritedCheck
0:
module setup
1: remoteLogin
0:
test.run options.methods: invalid test pattern "["
`
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
