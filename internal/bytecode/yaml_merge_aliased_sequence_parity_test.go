package bytecode_test

import "testing"

func TestParityYAMLMergeAliasedSequence_MergesOnEveryEntryPoint(t *testing.T) {
	// Arrange
	source := `import io;
import yaml;
import config;
class Box { any m = null; }
list<string> docs = [
    "a: &a {x: 1}\nb: &b {y: 2}\nl: &l [*a, *b]\nm:\n  <<: *l\n  z: 3\n",
    "l: &l [{x: 1}, {x: 9, y: 2}]\nm:\n  <<: *l\n  x: 0\n",
    "s: &s\n  - &m\n    a: 1\n    <<: *s\n",
    "l: &l [1, 2]\nm:\n  <<: *l\n",
];
for (string doc in docs) {
    try { io.println("parse ${yaml.parse(doc)}"); } catch (ParseError e) { io.println("parse ${e.message}"); }
    try { io.println("parseAs ${(yaml.parseAs(doc, Box) as Box).m}"); } catch (ParseError e) { io.println("parseAs ${e.message}"); }
    let r = yaml.reader(doc);
    list<string> events = [];
    while (r.hasNext()) { let ev = r.next() as dict<string, any>; events.push("${ev["type"]}=${ev["value"]}"); }
    io.println("reader ${events.join(" ")}");
    try { io.println("config.parse ${config.parse("yaml", doc)}"); } catch (ParseError e) { io.println("config.parse ${e.message}"); }
}
string doc = "m0: &m0 {k0: 1, k1: 1, k2: 1, k3: 1, k4: 1, k5: 1, k6: 1, k7: 1, k8: 1, k9: 1}\n";
for (i in range(1, 12)) {
    string prev = "*m${i - 1}";
    doc += "s${i}: &s${i} [${prev}, ${prev}, ${prev}, ${prev}, ${prev}, ${prev}, ${prev}, ${prev}, ${prev}, ${prev}]\n";
    doc += "m${i}: &m${i} {<<: *s${i}}\n";
}
try { yaml.parse(doc); io.println("bomb accepted"); } catch (ParseError e) { io.println("bomb ${e.message}"); }
let r = yaml.reader(doc);
any last = null;
while (r.hasNext()) { last = r.next(); }
io.println("bomb reader ${(last as dict<string, any>)["type"]}");
string nested = "s0: &s0 [{k0: 1, k1: 1, k2: 1, k3: 1, k4: 1, k5: 1, k6: 1, k7: 1, k8: 1, k9: 1}]\n";
for (i in range(1, 12)) {
    string m = "{<<: *s${i - 1}}";
    nested += "s${i}: &s${i} [${m}, ${m}, ${m}, ${m}, ${m}, ${m}, ${m}, ${m}, ${m}, ${m}]\n";
}
try { yaml.parse(nested); io.println("nested accepted"); } catch (ParseError e) { io.println("nested ${e.message}"); }
`
	want := `parse {"a": {"x": 1}, "b": {"y": 2}, "l": [{"x": 1}, {"y": 2}], "m": {"x": 1, "y": 2, "z": 3}}
parseAs {"x": 1, "y": 2, "z": 3}
reader startMap=null key=a startMap=null key=x value=1 endMap=null key=b startMap=null key=y value=2 endMap=null key=l startList=null startMap=null key=x value=1 endMap=null startMap=null key=y value=2 endMap=null endList=null key=m startMap=null key=x value=1 key=y value=2 key=z value=3 endMap=null endMap=null
config.parse <Config>
parse {"l": [{"x": 1}, {"x": 9, "y": 2}], "m": {"y": 2, "x": 0}}
parseAs {"y": 2, "x": 0}
reader startMap=null key=l startList=null startMap=null key=x value=1 endMap=null startMap=null key=x value=9 key=y value=2 endMap=null endList=null key=m startMap=null key=y value=2 key=x value=0 endMap=null endMap=null
config.parse <Config>
parse yaml: line 4: a merge key refers to a mapping that contains it
parseAs yaml: line 4: a merge key refers to a mapping that contains it
reader startMap=null key=s startList=null startMap=null error={"column": 0, "line": 4, "message": "yaml: line 4: a merge key refers to a mapping that contains it", "offset": -1}
config.parse yaml: line 4: a merge key refers to a mapping that contains it
parse yaml: line 3: a merge key needs a mapping or a sequence of mappings
parseAs yaml: line 3: a merge key needs a mapping or a sequence of mappings
reader startMap=null key=l startList=null value=1 value=2 endList=null key=m startMap=null error={"column": 0, "line": 3, "message": "yaml: line 3: a merge key needs a mapping or a sequence of mappings", "offset": -1}
config.parse yaml: line 3: a merge key needs a mapping or a sequence of mappings
bomb yaml: aliases expand to more than 100000 values
bomb reader error
nested yaml: aliases expand to more than 100000 values
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
