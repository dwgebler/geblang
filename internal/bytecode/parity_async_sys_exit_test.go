package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const asyncExitDonor = `module async_exit_donor;
import sys;
export async func quit(): int { sys.exit(12); return 1; }
export class Service { async func run(): int { sys.exit(13); return 1; } }
`

const asyncExitSource = `import io;
import sys;
import async;
import async_exit_donor as donor;

async func plain(): int { sys.exit(10); return 1; }
class Worker { async func run(): int { sys.exit(11); return 1; } }
func nested(): void { sys.exit(14); }
async func viaSync(): int { nested(); return 1; }
async func viaCallback(): list<int> { return [1].map(func(int x): int { sys.exit(15); return x; }); }

func report(callable fn): void {
    try {
        fn();
        io.println("returned");
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}

report(func(): void { await plain(); });
report(func(): void { await Worker().run(); });
report(func(): void { await donor.quit(); });
report(func(): void { await donor.Service().run(); });
report(func(): void { await viaSync(); });
report(func(): void { await viaCallback(); });
report(func(): void { await async.all([plain()]); });
io.println("continued");
`

func TestParityAsyncSysExitFailsTheTask(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "async_exit_donor.gb"), []byte(asyncExitDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, asyncExitSource)
	want := "async function attempted to exit with code 10\n" +
		"async function attempted to exit with code 11\n" +
		"async function attempted to exit with code 12\n" +
		"async function attempted to exit with code 13\n" +
		"async function attempted to exit with code 14\n" +
		"async function attempted to exit with code 15\n" +
		"async function attempted to exit with code 10\n" +
		"continued\n"
	if ev != want || vm != want {
		t.Fatalf("want:\n%s\nevaluator:\n%s\nvm:\n%s", want, ev, vm)
	}
}
