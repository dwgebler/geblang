package bytecode_test

import "testing"

func TestParityYAMLMergeKeys_ApplyWithYAML11Precedence(t *testing.T) {
	// Arrange
	source := `import io;
import yaml;
let doc = "base: &base\n  a: 1\n  b: 2\nother: &other\n  b: 20\n  c: 30\nbefore:\n  a: 9\n  <<: *base\nafter:\n  <<: *base\n  a: 9\nlist:\n  <<: [*other, *base]\n  z: 0\nquoted: {'<<': 1}\n";
io.println(yaml.parse(doc));
for (bad in ["a: {<<: 5}\n", "b: &b {x: 1}\na:\n  <<: *b\n  <<: *b\n", "a:\n  <<: {x: 1, x: 2}\n"]) {
    try {
        yaml.parse(bad as string);
    } catch (ParseError e) {
        io.println("${e.message} line=${e.line}");
    }
}
let r = yaml.reader("base: &base {a: 1, b: 2}\nd:\n  <<: *base\n  a: 9\n");
list<string> events = [];
while (r.hasNext()) { let ev = r.next(); events.push("${ev["type"]}=${ev["value"]}"); }
io.println(events.join(" "));
let text = yaml.stringify({"<<": {"a": 1}, "b": 2});
io.println(text.split("\n")[0]);
io.println(yaml.parse(text));
`
	want := "{\"base\": {\"a\": 1, \"b\": 2}, \"other\": {\"b\": 20, \"c\": 30}, \"before\": {\"a\": 9, \"b\": 2}, \"after\": {\"b\": 2, \"a\": 9}, \"list\": {\"b\": 20, \"c\": 30, \"a\": 1, \"z\": 0}, \"quoted\": {\"<<\": 1}}\n" +
		"yaml: line 1: a merge key needs a mapping or a sequence of mappings line=1\n" +
		"yaml: line 4: duplicate mapping key \"<<\" line=4\n" +
		"yaml: line 2: duplicate mapping key \"x\" line=2\n" +
		"startMap=null key=base startMap=null key=a value=1 key=b value=2 endMap=null key=d startMap=null key=b value=2 key=a value=9 endMap=null endMap=null\n" +
		"\"<<\":\n{\"<<\": {\"a\": 1}, \"b\": 2}\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityYAMLAllowDuplicateKeys_KeepsTheLastValue(t *testing.T) {
	// Arrange
	source := `import io;
import yaml;
class Box { int a = 0; }
let opts = {"allowDuplicateKeys": true};
io.println(yaml.parse("a: 1\nb: 2\na: 3\n", opts));
io.println((yaml.parseAs("a: 1\na: 3\n", Box, opts) as Box).a);
io.println("${yaml.tryParse("k: 1\nk: 2\n", opts)["ok"]} ${yaml.validate("k: 1\nk: 2\n", opts)} ${yaml.validateDetailed("k: 1\nk: 2\n", opts)["valid"]} ${yaml.validate("k: 1\nk: 2\n")}");
let r = yaml.reader("a: 1\na: 2\n", opts);
list<string> types = [];
while (r.hasNext()) { types.push(r.next()["type"] as string); }
io.println(types.join(" "));
try { yaml.parse("a: 1", {"allowDuplicates": true}); } catch (Error e) { io.println(e.message); }
`
	want := "{\"a\": 3, \"b\": 2}\n3\ntrue true true false\nstartMap key value key value endMap\n" +
		"yaml.parse options: unknown key \"allowDuplicates\"\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
