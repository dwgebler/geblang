package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const catchAnyBody = `
class AppError extends RuntimeError {}
func thrower(): void { throw AppError("deep"); }
try { throw ValueError("v"); } catch (any e) { io.println("any ${e.class} ${e.message}"); }
try { throw ValueError("v"); } catch (?any e) { io.println("nullable ${e.class}"); }
try { throw AppError("u"); } catch (any e) { io.println("user ${e.class} ${e instanceof RuntimeError}"); }
try { thrower(); } catch (any e) { io.println("from function ${e.message}"); }
try { int z = 0; io.println(1 // z); } catch (any e) { io.println("implicit ${e instanceof Error}"); }
try { io.println(json.parse("{")); } catch (any e) { io.println("native ${e instanceof Error}"); }
try { throw "plain"; } catch (any e) { io.println("string ${e.class}"); }
try {
    throw TypeError("t");
} catch (ValueError e) {
    io.println("wrong");
} catch (any e) {
    io.println("ordered ${e.class}");
} catch (Error e) {
    io.println("wrong");
}
try { throw IOError("i"); } catch (IOError | any e) { io.println("union ${e.class}"); }
class Service {
    func run(): string {
        try { throw ValueError("m"); } catch (any e) { return "method ${e.class}"; }
    }
}
io.println(Service().run());
`

const catchAnyExpected = `any ValueError v
nullable ValueError
user AppError true
from function deep
implicit true
native true
string RuntimeError
ordered TypeError
union IOError
method ValueError
`

func TestCatchAnyCatchesEveryError(t *testing.T) {
	eval, vm := parityOutputs(t, "import io;\nimport json;\n"+catchAnyBody)
	if eval != catchAnyExpected || vm != catchAnyExpected {
		t.Fatalf("eval:\n%s\nvm:\n%s", eval, vm)
	}
}

func TestCatchAnyCatchesCrossModuleThrows(t *testing.T) {
	dir := t.TempDir()
	lib := "module lib;\nexport class LibError extends RuntimeError {}\nexport func fail(): void { throw LibError(\"lib\"); }\nexport func failValue(): void { throw ValueError(\"val\"); }\n"
	if err := os.WriteFile(filepath.Join(dir, "lib.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import lib;
try { lib.fail(); } catch (any e) { io.println("lib ${e.class} ${e instanceof lib.LibError}"); }
try { lib.failValue(); } catch (lib.LibError e) { io.println("wrong"); } catch (any e) { io.println("value ${e.class}"); }
`
	want := "lib LibError true\nvalue ValueError\n"
	eval, vm := parityOutputsModulesDir(t, dir, src)
	if eval != want || vm != want {
		t.Fatalf("eval %q, vm %q", eval, vm)
	}
}

func TestCatchAnyNeverCatchesFatalError(t *testing.T) {
	src := `import io;
try {
    throw FatalError("stop");
} catch (any e) {
    io.println("wrong: caught fatal");
}
`
	evalOut, vmOut, evalErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), src)
	if evalOut != "" || vmOut != "" {
		t.Fatalf("fatal was caught: eval %q, vm %q", evalOut, vmOut)
	}
	for name, err := range map[string]error{"eval": evalErr, "vm": vmErr} {
		if err == nil || !strings.Contains(err.Error(), "stop") {
			t.Fatalf("%s: want uncaught FatalError, got %v", name, err)
		}
	}
}
