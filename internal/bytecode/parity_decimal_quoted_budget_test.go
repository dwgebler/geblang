package bytecode_test

import "testing"

func TestParityDecimalBudget_QuotedTextAndUnderscoreExponentsAreCharged(t *testing.T) {
	// Arrange
	source := `import io;
import json;
import xml;
class Prices {
    list<decimal> values = [];
}
list<string> quoted = [];
string body = "";
for (i in range(1, 11)) {
    quoted.push("\"1e9999\"");
    body = body + "<values>1e9_999</values>";
}
try {
    json.parseAs("{\"values\": [" + quoted.join(",") + "]}", Prices);
    io.println("json accepted");
} catch (Error e) {
    io.println(e.message);
}
try {
    xml.parseAs("<Prices>" + body + "</Prices>", Prices);
    io.println("xml accepted");
} catch (Error e) {
    io.println(e.message);
}
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "numbers in this document have exponents totalling more than 100000\nnumbers in this document have exponents totalling more than 100000\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q vm %q, want %q", eval, vm, want)
	}
}
