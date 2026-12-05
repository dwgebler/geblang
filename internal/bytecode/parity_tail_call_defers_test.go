package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const tailCallDefersDonor = `module tcdeferdonor;
import io;
export func countdown(int n): int {
    defer io.println("donor ${n}");
    if (n == 0) { return 0; }
    return countdown(n - 1);
}
`

func TestParityTailCallKeepsDefers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tcdeferdonor.gb"), []byte(tailCallDefersDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import tcdeferdonor;
func deep(int n): int {
    defer io.println("defer ${n}");
    if (n == 0) { return 0; }
    return deep(n - 1);
}
func cond(int n): int {
    if (n % 2 == 0) { defer io.println("cond ${n}"); }
    if (n == 0) { return 0; }
    return cond(n - 1);
}
func throws(int n): int {
    defer io.println("throws ${n}");
    if (n == 0) { throw ValueError("bottom"); }
    return throws(n - 1);
}
class M {
    func deep(int n): int { defer io.println("method ${n}"); if (n == 0) { return 0; } return this.deep(n - 1); }
    static func sdeep(int n): int { defer io.println("static ${n}"); if (n == 0) { return 0; } return M.sdeep(n - 1); }
}
func plain(int n): int { if (n == 0) { return 0; } return plain(n - 1); }
deep(2);
cond(3);
try { throws(1); } catch (ValueError e) { io.println(e.message); }
M().deep(1);
M.sdeep(1);
tcdeferdonor.countdown(1);
io.println(plain(5000));
`)
	want := "defer 0\ndefer 1\ndefer 2\ncond 0\ncond 2\nthrows 0\nthrows 1\nbottom\nmethod 0\nmethod 1\nstatic 0\nstatic 1\ndonor 0\ndonor 1\n0\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
