package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParityYAMLMergeCycle_IsACatchableParseErrorOnEveryEntryPoint(t *testing.T) {
	// Arrange
	file := filepath.Join(t.TempDir(), "cycle.yaml")
	if err := os.WriteFile(file, []byte("x: &x\n  a: 1\n  <<: *x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import yaml;
import config;
class Box { any x = null; }
list<string> docs = [
    "x: &x\n  a: 1\n  <<: *x\n",
    "x: &x\n  a: 1\n  <<: [*x]\n",
    "x: &x\n  a: 1\n  <<: [{b: 2}, *x]\n",
    "x: &x\n  a: 1\n  y: &y\n    <<: *x\n  <<: *y\n",
    "l:\n  - &m\n    a: 1\n    <<: *m\n",
];
for (string doc in docs) {
    try { yaml.parse(doc); } catch (ParseError e) { io.println("parse ${e.message}"); }
    try { yaml.parseAs(doc, Box); } catch (ParseError e) { io.println("parseAs ${e.message}"); }
    io.println("tryParse ${yaml.tryParse(doc)["error"]["line"]} validate ${yaml.validate(doc)} ${yaml.validateDetailed(doc)["valid"]}");
    let r = yaml.reader(doc);
    dict<string, any> last = {};
    while (r.hasNext()) { last = r.next() as dict<string, any>; }
    io.println("reader ${last["type"]}");
    try { config.parse("yaml", doc); } catch (ParseError e) { io.println("config.parse ${e.message}"); }
}
try { config.load({"files": [{"path": "FILE"}]}); } catch (ValueError e) { io.println("config.load ${e.message.startsWith("config.load: cannot parse")}"); }
io.println(yaml.parse("base: &b {a: 1}\nx: {<<: *b, c: 2}\ny: {<<: [*b, *b]}\n"));
`
	source = strings.Replace(source, "FILE", filepath.ToSlash(file), 1)
	block := func(line int) string {
		m := "yaml: line " + string(rune('0'+line)) + ": a merge key refers to a mapping that contains it"
		return "parse " + m + "\nparseAs " + m + "\ntryParse " + string(rune('0'+line)) + " validate false false\nreader error\nconfig.parse " + m + "\n"
	}
	want := block(3) + block(3) + block(3) + block(4) + block(4) +
		"config.load true\n" +
		"{\"base\": {\"a\": 1}, \"x\": {\"a\": 1, \"c\": 2}, \"y\": {\"a\": 1}}\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
