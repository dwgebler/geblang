package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestCheckRejectsConstReassignment(t *testing.T) {
	source := `import io;
func early(): void { late = 2; }
const late = 1;
const k = 1;
k = 5;
k += 1;
k++;
--k;
func f(): void { k *= 2; }
let lit = func(): void { k ??= 3; };
class C { func m(): void { k -= 1; } }
func local(): void { const q = 1; if (true) { q = 2; } }
func multi(): void { let a = 0; a, k = 1, 2; }
func dict(): void { {k} = {"k": 9}; }
func shadowFn(): void { int k = 2; k = 3; io.println(k); }
func shadowBlock(): void { if (true) { let k = 5; k += 1; io.println(k); } }
func param(int k): void { k = 4; }
`
	file := filepath.Join(t.TempDir(), "consts.gb")
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	got := map[int][]string{}
	for _, d := range diags {
		if strings.Contains(d.Message, "cannot assign to constant") {
			got[d.Line] = append(got[d.Line], d.Message)
		}
	}
	want := map[int]string{2: `"late"`, 5: `"k"`, 6: `"k"`, 7: `"k"`, 8: `"k"`, 9: `"k"`, 10: `"k"`, 11: `"k"`, 12: `"q"`, 13: `"k"`, 14: `"k"`}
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
