package bytecode_test

import (
	"strings"
	"testing"
)

const literalSpreadErrors = `import io;
func t(string label, func f): void {
    try { io.println("${label}: ok ${f()}"); } catch (RuntimeError e) { io.println("${label}: ${typeof(e)} ${e.message}"); }
}
class Itemish {
    func items(): list<any> { return [["k", 1]]; }
}
class Holder {
    dict<string, int> d = {"x": 1, ...{"y": 2}};
    any bad = 5;
    func spread(): any { return {"a": 1, ...this.bad}; }
}
class SubHolder extends Holder {}
any s = 5; any str = "ab"; any l = [1, 2]; any dd = {"b": 2}; any st = {1, 2}; any it = Itemish();
t("dict<-int", func(): any { return {"a": 1, ...s}; });
t("dict<-list", func(): any { return {"a": 1, ...l}; });
t("dict<-set", func(): any { return {"a": 1, ...st}; });
t("dict<-obj", func(): any { return {"a": 1, ...it}; });
t("set<-int", func(): any { return {1, ...s}; });
t("set<-str", func(): any { return {1, ...str}; });
t("set<-dict", func(): any { return {1, ...dd}; });
t("set<-obj", func(): any { return {1, ...it}; });
t("list<-int", func(): any { return [1, ...s]; });
t("list<-set", func(): any { return [1, ...st]; });
t("method", func(): any { return SubHolder().spread(); });
t("dict ok", func(): any { return {"a": 1, ...dd, "b": 3, ...{"c": 4}, "a": 5}; });
t("dict lead", func(): any { return {...dd, "z": 0}; });
t("set ok", func(): any { return {0, ...st, ...l, 7}; });
t("field", func(): any { return Holder().d; });
t("order", func(): any { list<int> o = []; any r = {"a": o.push(1), ...{"b": o.push(2)}, "c": o.push(3)}; return o; });
`

func TestLiteralSpreadErrorsParity(t *testing.T) {
	ev, vm := parityOutputs(t, literalSpreadErrors)
	if ev != vm {
		t.Fatalf("literal spread errors diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		"dict<-int: RuntimeError dict literal spread source must be dict, got int",
		"dict<-obj: RuntimeError dict literal spread source must be dict, got Itemish",
		"set<-int: RuntimeError set literal spread source must be set or list, got int",
		"set<-obj: RuntimeError set literal spread source must be set or list, got Itemish",
		"list<-int: RuntimeError spread element must be a list",
		"method: RuntimeError dict literal spread source must be dict, got int",
		`dict ok: ok {"a": 5, "b": 3, "c": 4}`,
		`dict lead: ok {"b": 2, "z": 0}`,
		"set ok: ok set{0, 1, 2, 7}",
		`field: ok {"x": 1, "y": 2}`,
		"order: ok [1, 2, 3]",
	} {
		if !strings.Contains(vm, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}
