package bytecode_test

import "testing"

func TestParityReflectStaticOverloadIsMemberValue(t *testing.T) {
	donor := `module rsoidonor;
import reflect;
export class Maker {
    static func make(int n): string { return "int"; }
    static func make(string s): string { return "string"; }
}
export class SubMaker extends Maker { }
export func reflected(): any { return reflect.staticMethod(Maker, "make"); }
`
	main := `import io;
import reflect;
import rsoidonor;
from rsoidonor import Maker, SubMaker;
class K {
    static func ov(int n): string { return "int"; }
    static func ov(string s): string { return "string"; }
}
class Sub extends K { }
class Own extends K {
    static func ov(bool b): string { return "bool"; }
}
class ImportedSub extends Maker { }
any r = reflect.staticMethod(K, "ov");
io.println([r == K.ov, r is K.ov, reflect.staticMethod(Sub, "ov") is Sub.ov, Sub.ov is K.ov, reflect.staticMethod(Own, "ov") is Own.ov, Own.ov == K.ov]);
io.println([reflect.staticMethod(Maker, "make") is Maker.make, reflect.staticMethod(rsoidonor.Maker, "make") == rsoidonor.Maker.make, rsoidonor.reflected() is Maker.make, reflect.staticMethod(SubMaker, "make") is SubMaker.make, reflect.staticMethod(ImportedSub, "make") is ImportedSub.make]);
dict<any, string> d = {r: "k", Maker.make: "m"};
set<any> s = {K.ov, r, Maker.make, rsoidonor.reflected()};
io.println([d[K.ov], d[reflect.staticMethod(Maker, "make")], s.length()]);
io.println([r(1), r("a"), reflect.staticMethod(ImportedSub, "make")("a")]);
`
	want := "[true, true, true, true, true, false]\n" +
		"[true, true, true, true, true]\n" +
		"[\"k\", \"m\", 2]\n" +
		"[\"int\", \"string\", \"string\"]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"rsoidonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
