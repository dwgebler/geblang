package bytecode_test

import "testing"

func TestParityYAMLDuplicateKeys_AreAParseErrorNamingTheKey(t *testing.T) {
	// Arrange
	source := `import io;
import yaml;
class Box { int a = 0; }
for (doc in ["a: 1\nb: 2\na: 3\n", "outer:\n  x: 1\n  x: 2\n", "1: a\n'1': b\n", "a: 1\nb: {a: 2}\n"]) {
    try {
        io.println(yaml.parse(doc as string));
    } catch (ParseError e) {
        io.println("${e.message} line=${e.line}");
    }
}
io.println(yaml.validate("k: 1\nk: 2\n"));
io.println(yaml.tryParse("k: 1\nk: 2\n")["ok"]);
try { yaml.parseAs("a: 1\na: 2\n", Box); } catch (ParseError e) { io.println(e.message); }
let r = yaml.reader("a: 1\na: 2\n");
while (r.hasNext()) { let ev = r.next(); io.println("${ev["type"]} ${ev["value"]}"); }
`
	want := "yaml: line 3: duplicate mapping key \"a\" line=3\n" +
		"yaml: line 3: duplicate mapping key \"x\" line=3\n" +
		"yaml: line 2: duplicate mapping key \"1\" line=2\n" +
		"{\"a\": 1, \"b\": {\"a\": 2}}\n" +
		"false\nfalse\n" +
		"yaml: line 2: duplicate mapping key \"a\"\n" +
		"startMap null\nkey a\nvalue 1\n" +
		"error {\"column\": 0, \"line\": 2, \"message\": \"yaml: line 2: duplicate mapping key \\\"a\\\"\", \"offset\": -1}\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
