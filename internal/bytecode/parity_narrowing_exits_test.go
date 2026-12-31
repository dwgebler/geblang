package bytecode_test

import "testing"

func TestInstanceofNarrowsAfterAnEarlyExit(t *testing.T) {
	source := `import io;
class Row { int n = 1; }
class Sub extends Row { int extra = 5; func only(): int { return 2; } }
class Has { Row row = Sub(); }
func early(Row r): int { if (!(r instanceof Sub)) { return 0; } return r.only() + r.extra; }
func inLoop(list<Row> rows): int {
    int total = 0;
    for (Row r in rows) { if (!(r instanceof Sub)) { continue; } total += r.only(); }
    return total;
}
func other(Row r): int { if (!(r instanceof Sub)) { return 0; } else { return r.only(); } }
func either(Row r, bool skip): int { if (!(r instanceof Sub) || skip) { return 0; } return r.only(); }
func ternary(Row r): int { return !(r instanceof Sub) ? 0 : r.only(); }
func notNull(?string s): int { if (!(s != null)) { return 0; } return s.length(); }
func field(Has h): int { if (h.row instanceof Sub) { return h.row.only(); } return 0; }
io.println("${early(Sub())} ${early(Row())} ${inLoop([Sub(), Row(), Sub()])} ${other(Sub())} ${either(Sub(), false)} ${ternary(Sub())} ${notNull("abc")} ${field(Has())}");
`

	evaluator, vm := parityOutputs(t, source)

	want := "7 0 4 2 2 2 3 2\n"
	if evaluator != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", evaluator, vm, want)
	}
}

func TestDictLoopWithOneVariableTakesTheEntry(t *testing.T) {
	source := `import io;
dict<string, int> ages = {"ann": 3};
for (list<any> entry in ages) { io.println("${entry[0]} ${entry[1]}"); }
for (list<any> entry in ages.items()) { io.println("${entry[0]} ${entry[1]}"); }
list<list<int>> pairs = [[1, 2]];
for (a, b in pairs) { io.println("${a + b}"); }
`

	evaluator, vm := parityOutputs(t, source)

	want := "ann 3\nann 3\n3\n"
	if evaluator != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", evaluator, vm, want)
	}
}
