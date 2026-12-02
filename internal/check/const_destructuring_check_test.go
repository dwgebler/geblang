package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestCheckRejectsConstDestructuringReassignment(t *testing.T) {
	source := `import io;
func early(): void { late = 2; }
const {late} = {"late": 1};
const [a, b] = [1, 2];
a = 5;
b += 1;
a++;
--b;
const p, q = 3, 4;
q = 1;
func f(): void { a *= 2; }
let lit = func(): void { b ??= 3; };
class C { func m(): void { a -= 1; } }
func local(): void { const [x, y] = [1, 2]; if (true) { y = 2; } }
func multi(): void { let c = 0; c, a = 1, 2; }
func list(): void { let c = 0; [c, b] = [1, 2]; }
func dict(): void { {a} = {"a": 9}; }
func shadowFn(): void { int a = 2; a = 3; io.println(a); }
func shadowBlock(): void { if (true) { let b = 5; b += 1; io.println(b); } }
func param(int a): void { a = 4; }
func nonConst(): void { let [m, n] = [1, 2]; m = 3; io.println(m + n); }
`
	file := filepath.Join(t.TempDir(), "consts.gb")
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	got := map[int][]string{}
	for _, d := range diags {
		if strings.Contains(d.Message, "cannot assign to constant") {
			got[d.Line] = append(got[d.Line], d.Message)
		}
	}
	want := map[int]string{2: `"late"`, 5: `"a"`, 6: `"b"`, 7: `"a"`, 8: `"b"`, 10: `"q"`, 11: `"a"`, 12: `"b"`, 13: `"a"`, 14: `"y"`, 15: `"a"`, 16: `"b"`, 17: `"a"`}
	for line, name := range want {
		if len(got[line]) != 1 || !strings.Contains(got[line][0], name) {
			t.Errorf("line %d: want one const error for %s, got %v", line, name, got[line])
		}
	}
	for line, msgs := range got {
		if _, ok := want[line]; !ok {
			t.Errorf("line %d: unexpected const error %v", line, msgs)
		}
	}
}
