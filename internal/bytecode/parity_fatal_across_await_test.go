package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const fatalAwaitDonor = `module fatalawaitdonor;
export async func fatal(): int { throw FatalError("donor fatal"); }
`

func TestParityFatalErrorAcrossAwaitRendersOnce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fatalawaitdonor.gb"), []byte(fatalAwaitDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	prelude := `import io;
import async;
import async.tasks as tasks;
import async.scope as ascope;
import fatalawaitdonor;
async func fatal(): int { throw FatalError("boom"); }
async func relay(): int { return await fatal(); }
`
	cases := []struct{ name, call, want string }{
		{"await", "await fatal();", "uncaught FatalError: boom\n  at fatal (line 6)\n  at <top level> (line 8)"},
		{"nested", "await relay();", "uncaught FatalError: boom\n  at fatal (line 6)\n  at relay (line 7)\n  at <top level> (line 8)"},
		{"task await", "fatal().await();", "uncaught FatalError: boom\n  at fatal (line 6)\n  at <top level> (line 8)"},
		{"all", "await async.all([fatal()]);", "uncaught FatalError: boom\n  at fatal (line 6)\n  at <top level> (line 8)"},
		{"race", "await async.race([fatal()]);", "uncaught FatalError: boom\n  at fatal (line 6)\n  at <top level> (line 8)"},
		{"run", `await async.run(func(): int { throw FatalError("runf"); });`, "uncaught FatalError: runf\n  at <closure> (line 8)\n  at <top level> (line 8)"},
		{"cross-module", "await fatalawaitdonor.fatal();", "uncaught FatalError: donor fatal\n  at fatal (fatalawaitdonor.gb:2)\n  at <top level> (line 8)"},
		{"tasks.map", `tasks.map([1], func(int x): int { throw FatalError("mapf"); });`, ""},
		{"tasks.parallel", `tasks.parallel([func(): int { throw FatalError("parf"); }]);`, ""},
		{"scope", `ascope.scope(func(any s): void { s.spawn(func(): int { throw FatalError("scopef"); }); });`, ""},
	}
	for _, c := range cases {
		source := prelude + "try { " + c.call + " } catch (any e) { io.println(\"WRONG\"); } finally { io.println(\"WRONG finally\"); }\n"
		ev, vm, evErr, vmErr := parityModulesDirWithErrors(t, dir, source)
		if evErr == nil || vmErr == nil || ev != "" || vm != "" || evErr.Error() != vmErr.Error() {
			t.Fatalf("%s: evaluator %q %v\nvm %q %v", c.name, ev, evErr, vm, vmErr)
		}
		if c.want != "" && vmErr.Error() != c.want {
			t.Fatalf("%s: got %q, want %q", c.name, vmErr.Error(), c.want)
		}
	}
}
