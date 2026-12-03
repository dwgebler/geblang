package bytecode_test

import "testing"

func TestPrimitiveOperandsRejectedParity(t *testing.T) {
	source := `import io;
func try_(string label, func run) {
    try { run(); io.println("${label}: accepted"); } catch (TypeError e) { io.println("${label}: ${e.message}"); }
}
class Tag { string label = "t"; }
any one = 1;
any yes = true;
any word = "ab";
any raw = "ab" as bytes;
try_("ident", func() { string s = "a"; s += one; });
try_("field", func() { Tag tag = Tag(); tag.label += one; });
try_("index", func() { list<string> l = ["x"]; l[0] += one; });
try_("dict", func() { dict<string, string> d = {"k": "v"}; d["k"] -= word; });
try_("bool", func() { let r = yes + yes; });
try_("repeat", func() { let r = word * 2; });
try_("bytes", func() { let r = raw + raw; });
try_("concat", func() { let r = word + "c"; });
try_("numeric", func() { let r = one + 1.5f; });
try_("shift", func() { let r = one << 2; });
`
	want := `ident: unsupported operands for +: string and int
field: unsupported operands for +: string and int
index: unsupported operands for +: string and int
dict: unsupported operands for -: string and string
bool: unsupported operands for +: bool and bool
repeat: unsupported operands for *: string and int
bytes: unsupported operands for +: bytes and bytes
concat: accepted
numeric: accepted
shift: accepted
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
