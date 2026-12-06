package bytecode_test

import "testing"

func TestModuleValueKeysParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"modkey_target.gb": "module modkey_target;\n\nexport func ping(): string { return \"pong\"; }\n",
		"modkey_other.gb":  "module modkey_other;\n\nexport func ping(): string { return \"other\"; }\n",
		"modkey_relay.gb": `module modkey_relay;

import reflect;
import modkey_target as relayed;

export func target(): any { return reflect.module("relayed"); }
`,
	}, `import io;
import reflect;
import modkey_target;
import modkey_target as t;
import modkey_other as o;
import modkey_relay as r;

let direct = reflect.module("modkey_target");
let aliased = reflect.module("t");
let relayed = r.target();
let other = reflect.module("o");
dict<any, int> keyed = {};
keyed[direct] = 1;
keyed[aliased] = 2;
keyed[relayed] = 3;
keyed[other] = 4;
io.println("${keyed.length()} ${keyed[direct]} ${keyed.hasKey(reflect.module("t"))}");
io.println(([direct, aliased, relayed, other] as set).length());
io.println("${direct == aliased} ${aliased == relayed} ${direct == other} ${direct is aliased}");
io.println("${{direct}.contains(relayed)} ${[direct, other].difference([aliased]).length()} ${[direct, aliased, relayed].frequencies().length()}");
`)
	if ev != vm {
		t.Fatalf("module keys diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "2 3 true\n2\ntrue true false true\ntrue 1 1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
