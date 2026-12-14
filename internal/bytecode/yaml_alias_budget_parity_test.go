package bytecode_test

import "testing"

func TestParityYAMLAliasExpansionIsBudgetedAndAnchorsReusable(t *testing.T) {
	// Arrange
	source := `import io;
import yaml;

string bomb = "a: &a [x,x,x,x,x,x,x,x,x]\n";
for (pair in [["b", "a"], ["c", "b"], ["d", "c"], ["e", "d"], ["f", "e"], ["g", "f"]]) {
    string ref = "*" + pair[1];
    bomb = bomb + pair[0] + ": &" + pair[0] + " [" + [ref, ref, ref, ref, ref, ref, ref, ref, ref].join(",") + "]\n";
}
try {
    yaml.parse(bomb);
    io.println("parse: accepted");
} catch (Error e) {
    io.println("parse: ${e.message}");
}
let r = yaml.reader(bomb);
string last = "";
while (r.hasNext()) {
    last = "${r.next()["type"]}";
}
io.println("reader last: ${last}");

string reuse = "base: &b {x: 1}\none: *b\ntwo: *b\n";
io.println(yaml.parse(reuse));
let s = yaml.reader(reuse);
list<string> types = [];
while (s.hasNext()) {
    types.push("${s.next()["type"]}");
}
io.println(types.join(" "));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "parse: yaml: aliases expand to more than 100000 values\n" +
		"reader last: error\n" +
		"{\"base\": {\"x\": 1}, \"one\": {\"x\": 1}, \"two\": {\"x\": 1}}\n" +
		"startMap key startMap key value endMap key startMap key value endMap key startMap key value endMap endMap\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
