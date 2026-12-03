package bytecode_test

import "testing"

func TestNestedWriteBarrierParity(t *testing.T) {
	source := `import io;
func try_(string label, func write) {
    try { write(); io.println("${label}: accepted"); } catch (TypeError e) { io.println("${label}: ${e.message}"); }
}
list<list<int>> grid = [[1]];
list<any> anyInts = [1];
any words = ["s"];
any wide = anyInts;
any row = [2];
any deep = [["s"]];
try_("words", func() { grid.push(words); });
try_("list<any>", func() { grid.push(wide); });
try_("index", func() { grid[0] = words; });
try_("row", func() { grid.push(row); });
try_("adopted", func() { row.push("x"); });
try_("depth3", func() { list<list<list<int>>> cube = []; cube.push(deep); });
any first = grid[0];
try_("inner", func() { first.push("x"); });
io.println(grid.length());
`
	want := `words: cannot push list to list<list<int>>
list<any>: cannot push list to list<list<int>>
index: cannot assign list to list<list<int>>
row: accepted
adopted: cannot push string to list<int>
depth3: cannot push list to list<list<list<int>>>
inner: cannot push string to list<int>
2
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
