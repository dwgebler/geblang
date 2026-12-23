package bytecode_test

import "testing"

func TestParityDecimalText_PlainNotationAndDocumentExponentBudget(t *testing.T) {
	// Arrange
	source := `import io;
import json;
for (text in ["12.50", "+1.5", ".5", "2E-3", "0x10", "1p5", "1E5e0", "1/3", "Inf"]) {
    try {
        io.println("${text} -> ${text as decimal}");
    } catch (ValueError e) {
        io.println("${text} -> ValueError");
    }
}
func doc(int count): string {
    list<string> parts = [];
    for (i in range(1, count)) {
        parts.push("1e9999");
    }
    return "[" + parts.join(",") + "]";
}
io.println((json.parse(doc(10)) as list<any>).length());
try {
    json.parse(doc(11));
} catch (Error e) {
    io.println(e.message);
}
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "12.50 -> 12.5\n+1.5 -> 1.5\n.5 -> 0.5\n2E-3 -> 0.002\n0x10 -> ValueError\n1p5 -> ValueError\n1E5e0 -> ValueError\n1/3 -> ValueError\nInf -> ValueError\n10\nnumbers in this document have exponents totalling more than 100000\n"
	if vm != want || eval != want {
		t.Fatalf("vm=%q eval=%q want %q", vm, eval, want)
	}
}
