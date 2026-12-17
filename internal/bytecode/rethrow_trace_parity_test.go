package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rethrowDonorModule = `module rethrowdonor;

export func rethrow(any e): void {
    throw e;
}

export func run(callable cb): void {
    cb();
}
`

const rethrowMatrixSource = `import io;
import errors;
import rethrowdonor;

class AppError extends Error {}
class Base { func again(any e): void { throw e; } }
class Child extends Base {}
func src(): void { throw ValueError("s"); }
func mid(): void { src(); }
func raiseApp(): void { throw AppError("app"); }

any saved = null;
try { mid(); } catch (ValueError e) { saved = e; }
let want = "${errors.frames(saved)}";

func check(string label, callable action): void {
    try {
        action();
        io.println("${label}: no throw");
    } catch (Error e) {
        let got = "${errors.frames(e)}";
        io.println(got == want ? "${label}: same" : "${label}: ${got}");
    }
}
func deco(any next): any { return func(): void { next(); }; }
@deco
func decorated(): void { throw saved; }
class S { func __string(): string { throw saved; } }
class It { func __next(): any { throw saved; } func __done(): bool { return false; } }
func gen(): generator<int> { throw saved; yield 1; }
async func task(): int { throw saved; return 1; }

check("function", func(): void { throw saved; });
check("method", func(): void { Base().again(saved); });
check("inherited", func(): void { Child().again(saved); });
check("map", func(): void { [1].map(func(int x): int { throw saved; }); });
check("sortBy", func(): void { [2, 1].sortBy(func(int x): int { throw saved; }); });
check("string", func(): void { let s = "${S()}"; });
check("iterator", func(): void { for (x in It()) {} });
check("generator", func(): void { for (x in gen()) {} });
check("task", func(): void { await task(); });
check("decorated", func(): void { decorated(); });
check("module", func(): void { rethrowdonor.rethrow(saved); });
check("module callback", func(): void { rethrowdonor.run(func(): void { throw saved; }); });

any app = null;
try { raiseApp(); } catch (AppError e) { app = e; }
let appCount = errors.frames(app).length();
func appGen(): generator<int> { throw app; yield 1; }
func appViaGen(): void { for (x in appGen()) {} }
func appViaMap(): void { [1].map(func(int x): int { throw app; }); }
for (i in 0..<3) {
    try { appViaGen(); } catch (AppError e) {}
    try { appViaMap(); } catch (AppError e) {}
}
io.println("app frames kept: ${errors.frames(app).length() == appCount}");

func logged(): generator<int> {
    try { src(); } catch (ValueError e) { throw e; }
    yield 1;
}
func consume(): void { for (x in logged()) {} }
try { consume(); } catch (ValueError e) { io.println("logged: ${errors.frames(e)}"); }
`

func TestParityRethrownErrorKeepsItsFirstTrace(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rethrowdonor.gb"), []byte(rethrowDonorModule), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, rethrowMatrixSource)

	// Assert
	if ev != vm {
		t.Fatalf("diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	lines := strings.Split(strings.TrimSpace(vm), "\n")
	if len(lines) != 14 {
		t.Fatalf("got %d lines:\n%s", len(lines), vm)
	}
	for _, line := range lines[:12] {
		if !strings.HasSuffix(line, ": same") {
			t.Fatalf("rethrow changed the trace: %s\n%s", line, vm)
		}
	}
	if lines[12] != "app frames kept: true" {
		t.Fatalf("user error trace grew across rethrows:\n%s", vm)
	}
	if !strings.Contains(lines[13], `"function": "consume"`) {
		t.Fatalf("a rethrow inside the raising body lost its consumer frames:\n%s", vm)
	}
}
