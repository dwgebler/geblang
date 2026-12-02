package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRejectsWritesToFromImportedNames(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "donor.gb", `module donor;
export int total = 1;
export list<int> items = [];
export const int LIMIT = 3;
export func bump(): void { total += 1; }
export class Box {}
`)
	main := `from donor import total, items, LIMIT, bump, Box;
from donor import total as t;
total = 2;
t += 1;
total++;
--t;
items = [];
LIMIT = 4;
bump = func(): void {};
Box = null;
int x = 0;
[total, x] = [1, 2];
total, x = 3, 4;
func f(): void { total = 5; }
let g = func(): void { t = 6; };
class K { func m(): void { items = [1]; } }
func nested(): void {
    from donor import total as inner;
    inner = 7;
}
func shadow(int total): int { total = 8; return total; }
func local(): int { int t = 1; t += 1; return t; }
func loop(): int { int s = 0; for (total in [1, 2]) { total = total * 2; s += total; } return s; }
func caught(): void { try { throw RuntimeError("x"); } catch (RuntimeError t) { t = RuntimeError("y"); } }
items.push(1);
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, d.String())
		}
	}
	want := []string{
		`3:1: error[semantic]: cannot assign to imported name "total"`,
		`4:1: error[semantic]: cannot assign to imported name "t"`,
		`5:1: error[semantic]: cannot assign to imported name "total"`,
		`6:3: error[semantic]: cannot assign to imported name "t"`,
		`7:1: error[semantic]: cannot assign to imported name "items"`,
		`8:1: error[semantic]: cannot assign to imported name "LIMIT"`,
		`9:1: error[semantic]: cannot assign to imported name "bump"`,
		`10:1: error[semantic]: cannot assign to imported name "Box"`,
		`12:2: error[semantic]: cannot assign to imported name "total"`,
		`13:1: error[semantic]: cannot assign to imported name "total"`,
		`14:18: error[semantic]: cannot assign to imported name "total"`,
		`15:24: error[semantic]: cannot assign to imported name "t"`,
		`16:28: error[semantic]: cannot assign to imported name "items"`,
		`19:5: error[semantic]: cannot assign to imported name "inner"`,
	}
	joined := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("missing diagnostic %q in:\n%s", w, joined)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d errors, want %d:\n%s", len(got), len(want), joined)
	}
}
