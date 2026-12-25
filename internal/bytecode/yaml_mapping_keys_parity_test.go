package bytecode_test

import "testing"

func TestYAMLMappingKeys_AliasesAndCollections_MatchOnBothBackends(t *testing.T) {
	src := `import io;
import yaml;
class Handler implements yaml.YamlStreamInterface {
    list<string> seen = [];
    func onStartMap(): void {}
    func onEndMap(): void {}
    func onStartList(): void {}
    func onEndList(): void {}
    func onKey(string key): void { this.seen.push(key); }
    func onValue(any value): void {}
    func onError(any error): void { this.seen.push("error ${error["message"]}"); }
}
class Base { int port; }
class Sub extends Base { string host; }
func show(string text, dict<string, any> opts = {}): void {
    try { io.println("parse ${yaml.parse(text, opts)}"); } catch (ParseError e) { io.println("parse ${e.line} ${e.message}"); }
    let h = Handler();
    try { yaml.stream(text, h, opts); } catch (Error e) { h.seen.push("thrown"); }
    string seen = h.seen.join(" ");
    io.println("stream " + (seen.length() > 120 ? "${h.seen.length()} " + h.seen[h.seen.length() - 1] : seen));
}
show("a: &k foo\n*k : x\nn: {*k : {*k : y}}");
show("a: &k foo\nb: {*k : 1, foo: 2}");
show("a: &k foo\nb: {*k : 1, foo: 2}", {"allowDuplicateKeys": true});
show("a: &m {x: 1}\nb: 2\n? *m\n: z");
show("a: 1\n? {deep: [1, 2]}\n: z");
show("a: &m {? [1] : 2}");
show("n: &k foo\nm: &m {*k : 1}\nb: {<<: [*m, *m], c: 1}");
show("&a k: *a\n*a : 2");
show("a: &k " + "k".repeat(65536) + "\nl: [" + "{*k : 1},".repeat(200) + "]");
show("a: &k " + "k".repeat(65536) + "\nl: {" + "*k : 1,".repeat(200) + "}", {"allowDuplicateKeys": true});
show("a: &k " + "k".repeat(65536) + "\nm: &m {*k : 1}\nl: [" + "{<<: *m},".repeat(200) + "]");
let sub = yaml.parseAs("a: &p port\nb: &h host\n*p : 80\n*h : x", Sub);
io.println("${sub.port} ${sub.host}");
`
	limit := "yaml: aliases expand to more than 8 MiB of mapping keys and long integers"
	want := `parse {"a": "foo", "foo": "x", "n": {"foo": {"foo": "y"}}}
stream a foo n foo foo
parse 2 yaml: line 2: duplicate mapping key "foo"
stream a b foo error yaml: line 2: duplicate mapping key "foo"
parse {"a": "foo", "b": {"foo": 2}}
stream a b foo foo
parse 3 yaml: line 3: a mapping key must be a scalar
stream error yaml: line 3: a mapping key must be a scalar
parse 2 yaml: line 2: a mapping key must be a scalar
stream error yaml: line 2: a mapping key must be a scalar
parse 1 yaml: line 1: a mapping key must be a scalar
stream a error yaml: line 1: a mapping key must be a scalar
parse {"n": "foo", "m": {"foo": 1}, "b": {"foo": 1, "c": 1}}
stream n m foo b foo c
parse 2 yaml: line 2: duplicate mapping key "k"
stream k error yaml: line 2: duplicate mapping key "k"
`
	want += "parse 0 " + limit + "\nstream 131 error " + limit + "\n" +
		"parse 0 " + limit + "\nstream a l error " + limit + "\n" +
		"parse 0 " + limit + "\nstream 68 error " + limit + "\n80 x\n"

	ev, vm := parityOutputsStdlib(t, src)

	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
