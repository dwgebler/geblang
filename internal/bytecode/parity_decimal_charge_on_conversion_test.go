package bytecode_test

import "testing"

func TestParityDecimalBudget_ChargesOnlyTextConvertedToDecimal(t *testing.T) {
	// Arrange
	source := `import io;
import json;
import yaml;
import toml;
class Codes {
    list<string> values = [];
}
class Mixed {
    list<decimal> numbers = [];
    list<decimal> quoted = [];
}
class Line {
    decimal price = 0;
}
class Order {
    list<Line> lines = [];
}
class Built {
    list<decimal> values;
    func Built(list<decimal> values) {
        this.values = values;
    }
}
func repeated(string item, int count): string {
    list<string> parts = [];
    for (i in range(1, count)) {
        parts.push(item);
    }
    return "[" + parts.join(",") + "]";
}
func attempt(string label, func(): any parse): void {
    try {
        parse();
        io.println(label + " accepted");
    } catch (Error e) {
        io.println(label + " " + e.message);
    }
}
string quoted = repeated("\"1e9999\"", 11);
list<string> lines = [];
for (i in range(1, 11)) {
    lines.push("{\"price\": \"1e9999\"}");
}
attempt("json codes", func(): any { return json.parseAs("{\"values\": " + quoted + "}", Codes); });
attempt("yaml codes", func(): any { return yaml.parseAs("values: " + quoted, Codes); });
attempt("toml codes", func(): any { return toml.parseAs("values = " + quoted, Codes); });
attempt("mixed 5+5", func(): any { return json.parseAs("{\"numbers\": " + repeated("1e9999", 5) + ", \"quoted\": " + repeated("\"1e9999\"", 5) + "}", Mixed); });
attempt("mixed 6+5", func(): any { return json.parseAs("{\"numbers\": " + repeated("1e9999", 6) + ", \"quoted\": " + repeated("\"1e9999\"", 5) + "}", Mixed); });
attempt("nested", func(): any { return json.parseAs("{\"lines\": [" + lines.join(",") + "]}", Order); });
attempt("constructor", func(): any { return toml.parseAs("values = " + quoted, Built); });
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	over := "numbers in this document have exponents totalling more than 100000"
	want := "json codes accepted\nyaml codes accepted\ntoml codes accepted\nmixed 5+5 accepted\nmixed 6+5 " + over + "\nnested " + over + "\nconstructor " + over + "\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm   %q\nwant %q", eval, vm, want)
	}
}
