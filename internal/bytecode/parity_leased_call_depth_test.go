package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const leasedDepthDonor = `module leasedepthdonor;
export func id(int n): int { return n; }
export func bounce(any f, int n): int { return f(n + 1); }
export func down(int n): int { if (n == 0) { return 0; } return 1 + down(n - 1); }
export class Walker {
    func step(int n): int { return n; }
}
`

func writeLeasedDepthDonor(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "leasedepthdonor.gb"), []byte(leasedDepthDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestParityLeasedCallsHitDepthLimit(t *testing.T) {
	dir := writeLeasedDepthDonor(t)
	prelude := "import io;\nimport leasedepthdonor;\n"
	limit := "uncaught FatalError: maximum call depth exceeded (40)\n"
	cases := []struct{ name, body, want string }{
		{"imported function at the limit", "func r(int n): int { if (n == 39) { return leasedepthdonor.id(n); } return r(n + 1); }\nio.println(r(0));\n",
			limit + "  at r (line 3)\n  at r (line 3) [x39]\n  at <top level> (line 4)"},
		{"imported function below the limit", "func r(int n): int { if (n == 38) { return leasedepthdonor.id(n); } return r(n + 1); }\nio.println(r(0));\n", "38\n"},
		{"imported method at the limit", "let w = leasedepthdonor.Walker();\nfunc r(int n): int { if (n == 39) { return w.step(n); } return r(n + 1); }\nio.println(r(0));\n",
			limit + "  at r (line 4)\n  at r (line 4) [x39]\n  at <top level> (line 5)"},
		{"inherited method at the limit", "class Local extends leasedepthdonor.Walker {}\nlet l = Local();\nfunc r(int n): int { if (n == 39) { return l.step(n); } return r(n + 1); }\nio.println(r(0));\n",
			limit + "  at r (line 5)\n  at r (line 5) [x39]\n  at <top level> (line 6)"},
		{"callback ping-pong", "func hop(int n): int { return 1 + leasedepthdonor.bounce(hop, n); }\nhop(0);\n",
			limit + strings.Repeat("  at bounce (leasedepthdonor.gb:3)\n  at hop (line 3)\n", 20) + "  at <top level> (line 4)"},
		{"imported recursion continues caller depth", "func r(int n): int { if (n == 30) { return leasedepthdonor.down(20); } return r(n + 1); }\nr(0);\n",
			limit + "  at down (leasedepthdonor.gb:4)\n  at down (leasedepthdonor.gb:4) [x8]\n  at r (line 3) [x31]\n  at <top level> (line 4)"},
	}
	for _, c := range cases {
		ev, vm := depthLimitOutputs(t, dir, prelude+c.body, 40)
		if ev != c.want {
			t.Fatalf("%s: evaluator output %q, want %q", c.name, ev, c.want)
		}
		if vm != c.want {
			t.Fatalf("%s: vm output %q, want %q", c.name, vm, c.want)
		}
	}
}

func TestParityRepeatedLeasedCallsKeepCallerDepth(t *testing.T) {
	dir := writeLeasedDepthDonor(t)
	source := `import io;
import leasedepthdonor;
func r(int n): int {
    if (n == 30) {
        int t = 0;
        for (let int i = 0; i < 200; i++) {
            t += leasedepthdonor.down(5) + leasedepthdonor.Walker().step(1);
        }
        return t;
    }
    return r(n + 1);
}
io.println(r(0));
io.println(leasedepthdonor.down(37));
`
	ev, vm := depthLimitOutputs(t, dir, source, 40)
	want := "1200\n37\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
