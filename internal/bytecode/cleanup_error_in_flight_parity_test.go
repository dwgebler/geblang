package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const inFlightLib = `module lib;
import io;
export func back(any f): any { return f(); }
export func fail(string s): void { throw IOError("lib fail ${s}"); }
export func guarded(any cleanup, any work): any { defer cleanup(); return work(); }
export func twice(any cleanup, any work): any { defer io.println("lib first defer"); defer cleanup(); return work(); }
export func outer(any cleanup, any work): any { try { return guarded(cleanup, work); } catch (ValueError e) { return "lib caught ${e.message}"; } }
export func sweep(any g, any work): any { try { for (x in g()) { work(); } } catch (ValueError e) { return "lib caught ${e.message}"; } return "no error"; }
export class Probe {
    any f;
    func Probe(any f) { this.f = f; f(); }
    func poke(): any { return (this.f)(); }
    func run(any cleanup, any work): any { defer cleanup(); return work(); }
    static func st(any f): any { return f(); }
}
`

const inFlightBody = `import io;
import lib;
func nothing(): any { return 0; }
func quiet(): any { try { throw IOError("own failure"); } catch (IOError e) { return "swallowed"; } }
func swallow(): any { try { lib.fail("cleanup"); } catch (IOError e) { return "swallowed"; } }
func nested(): any { try { lib.back(loud); } catch (IOError e) { return "swallowed"; } }
func loud(): any { throw IOError("cleanup failed"); }
func work(): any { WORK }
func closing(): generator<int> { try { yield 1; yield 2; } finally { CLEANUP(); } }
func run(): any { CASE }
func show(): void {
    try { io.println("returned ${run()}"); } catch (ValueError e) { io.println("handled ValueError ${e.message}"); } catch (Error e) { io.println("other ${e.class}: ${e.message}"); }
}
`

var inFlightCases = []string{
	`defer CLEANUP(); return work();`,
	`defer lib.back(CLEANUP); return work();`,
	`any fn = lib.back; defer fn(CLEANUP); return work();`,
	`defer [1].map(func(int x): any { return CLEANUP(); }); return work();`,
	`defer [1].map(func(int x): any { return lib.back(CLEANUP); }); return work();`,
	`defer lib.Probe(CLEANUP); return work();`,
	`defer lib.Probe.st(CLEANUP); return work();`,
	`let p = lib.Probe(nothing); p.f = CLEANUP; defer p.poke(); return work();`,
	`try { defer lib.back(CLEANUP); return work(); } finally { io.println("finally ran"); }`,
	`return lib.guarded(CLEANUP, work);`,
	`return lib.twice(CLEANUP, work);`,
	`return lib.outer(CLEANUP, work);`,
	`return lib.Probe(nothing).run(CLEANUP, work);`,
	`return lib.sweep(closing, work);`,
	`for (x in closing()) { work(); } return 0;`,
}

func TestCleanupDuringUnwinding_ErrorInFlight_ReachesItsOwnHandler(t *testing.T) {
	works := map[string]string{
		"handled ValueError work failed":               `throw ValueError("work failed");`,
		"other RuntimeError: integer division by zero": `int z = 0; return 1 // z;`,
	}
	for _, unit := range inFlightCases {
		for _, cleanup := range []string{"quiet", "swallow", "nested", "loud"} {
			for want, work := range works {
				body := strings.NewReplacer("WORK", work, "CLEANUP", cleanup).Replace(strings.Replace(inFlightBody, "CASE", unit, 1))
				for name, files := range map[string][2]string{
					"entry script": {"", body + "show();\n"},
					"module":       {"module home;\n" + body + "export func start(): void { show(); }\n", "import home;\nhome.start();\n"},
				} {
					dir := t.TempDir()
					for file, text := range map[string]string{"lib.gb": inFlightLib, "home.gb": files[0]} {
						if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
							t.Fatal(err)
						}
					}

					ev, vm := depthLimitOutputs(t, dir, files[1], 1000)

					caughtInLibrary := strings.Contains(unit, "lib.outer") || strings.Contains(unit, "lib.sweep")
					replacedByFinally := cleanup == "loud" && strings.Contains(unit, "closing")
					if !caughtInLibrary && !replacedByFinally && !strings.Contains(ev, want) {
						t.Fatalf("%s, %s with %s: evaluator lost the error in flight (want %q): %s", name, unit, cleanup, want, ev)
					}
					if ev != vm {
						t.Fatalf("%s, %s with %s, %s:\nevaluator: %s\nvm: %s", name, unit, cleanup, work, ev, vm)
					}
				}
			}
		}
	}
}

func TestCleanupDuringUnwinding_ExitInFlight_LeavesCleanupCodeItsOwnErrors(t *testing.T) {
	dir := t.TempDir()
	lib := "module lib;\nexport func back(any f): any { return f(); }\n"
	if err := os.WriteFile(filepath.Join(dir, "lib.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io; import sys; import lib;
func noisy(): any {
    try {
        try { throw ValueError("x"); } finally { io.println("fin"); }
    } catch (ValueError e) { io.println("caught x"); }
    io.println("after");
    return 0;
}
func inner(): void { defer sys.exit(3); throw IOError("in flight"); }
func mid(): void { defer [1].map(func(int v): any { return noisy(); }); inner(); }
func outer(): void { defer lib.back(noisy); defer io.println("outer defer"); mid(); }
try { outer(); } finally { io.println("top finally"); }
`
	want := "fin\ncaught x\nafter\nouter defer\nfin\ncaught x\nafter\ntop finally\n"

	evOut, evCode, vmOut, vmCode := exitParityOutputs(t, dir, source)

	if evOut != want || evCode != 3 {
		t.Fatalf("evaluator: exit %d output %q, want exit 3 output %q", evCode, evOut, want)
	}
	if vmOut != want || vmCode != 3 {
		t.Fatalf("vm: exit %d output %q, want exit 3 output %q", vmCode, vmOut, want)
	}
}
