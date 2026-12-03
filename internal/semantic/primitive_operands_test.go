package semantic_test

import (
	"strings"
	"testing"
)

func TestPrimitiveOperandsRejectedLikeRuntime(t *testing.T) {
	input := `func ops(string s, int i, float f, decimal d, bool b, bytes raw): void {
    let a1 = s + i;
    s += 1;
    let a2 = s * 2;
    let a3 = s - s;
    let a4 = b + b;
    let a5 = raw + raw;
    let a6 = f & i;
    let a7 = d << 1;
    let a8 = i % s;
    list<string> names = ["x"];
    names[0] += 1;
    dict<string, string> labels = {"k": "v"};
    labels["k"] -= "v";
}
`
	want := strings.Join([]string{
		"2:16: unsupported operands for +: string and int",
		"3:7: unsupported operands for +: string and int",
		"4:16: unsupported operands for *: string and int",
		"5:16: unsupported operands for -: string and string",
		"6:16: unsupported operands for +: bool and bool",
		"7:18: unsupported operands for +: bytes and bytes",
		"8:16: unsupported operands for &: float and int",
		"9:16: unsupported operands for <<: decimal and int",
		"10:16: unsupported operands for %: int and string",
		"12:14: unsupported operands for +: string and int",
		"14:17: unsupported operands for -: string and string",
	}, "\n")
	if got := branchDiagnostics(t, input); got != want {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", got, want)
	}
}

func TestPrimitiveOperandsRuntimeAcceptedStayClean(t *testing.T) {
	input := `class Vec {
    int x;
    func Vec(int x) { this.x = x; }
    func __add(any o): Vec { return Vec(this.x + 1); }
    func __mul(any o): Vec { return Vec(this.x * 2); }
}
func ops(string s, int i, float f, decimal d, any v, ?string maybe): void {
    let a1 = s + "t";
    s += "u";
    let a2 = i + f;
    let a3 = d * i;
    let a4 = i / i;
    let a5 = d ** 2;
    let a6 = i << 2;
    let a7 = i & 3 | 4 ^ 5 >> 1;
    let a8 = s + v;
    let a9 = Vec(1) + "s";
    let a10 = Vec(1) * s;
    list<int> xs = [1];
    xs[0] += 1;
    if (maybe != null) {
        let a11 = maybe + "!";
    }
}
`
	if got := branchDiagnostics(t, input); got != "" {
		t.Fatalf("unexpected diagnostics:\n%s", got)
	}
}
