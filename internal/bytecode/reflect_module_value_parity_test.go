package bytecode_test

import "testing"

func TestReflectModuleValue_NativeModuleShowsItsNameAndMembers(t *testing.T) {
	const source = `import io;
import math;
import math as mm;
import json;
import web.http as wh;
import reflect;

func show(any m): void {
    io.println("${m} ${typeof(m)} ${dir(m).length() > 0}");
}
show(reflect.module("math"));
show(reflect.module("mm"));
show(reflect.module("json"));
show(reflect.module("wh"));
let m = reflect.module("math");
io.println("${dir(m).contains("sqrt")} ${dir(m).contains("nope")}");
io.println("${m == reflect.module("mm")} ${m.sqrt(9.0)}");
dict<any, int> byModule = {m: 1};
io.println(byModule[reflect.module("mm")]);
io.println("${reflect.module("math")} ${reflect.module("json") == m}");
`
	ev, vm := parityOutputsStdlib(t, source)

	want := `<module math> module true
<module mm> module true
<module json> module true
<module wh> module true
true false
true 3
1
<module math> false
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nVM:\n%s\nwant:\n%s", ev, vm, want)
	}
}
