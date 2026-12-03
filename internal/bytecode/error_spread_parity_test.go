package bytecode_test

import "testing"

func TestParitySpreadIntoBuiltinErrorClasses(t *testing.T) {
	source := `import io;
func probe(string label, callable f) {
    try { any e = f(); io.println("${label}: ${typeof(e)} [${e.message}]"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); }
}
list<any> one = ["m"];
list<any> none = [];
dict<string, any> named = {"message": "d"};
probe("Error", func(): any { return Error(...one); });
probe("RuntimeError", func(): any { return RuntimeError(...one); });
probe("TypeError", func(): any { return TypeError(...named); });
probe("ValueError", func(): any { return ValueError(...one); });
probe("IOError", func(): any { return IOError(...named); });
probe("ParseError", func(): any { return ParseError(...one); });
probe("MatchError", func(): any { return MatchError(...named); });
probe("ImmutableError", func(): any { return ImmutableError(...one); });
probe("PermissionError", func(): any { return PermissionError(...named); });
probe("AssertionError", func(): any { return AssertionError(...one); });
probe("FatalError", func(): any { return FatalError(...named); });
probe("TimeoutError", func(): any { return TimeoutError(...one); });
probe("TlsError", func(): any { return TlsError(...named); });
probe("CancelledError", func(): any { return CancelledError(...one); });
probe("empty", func(): any { return RuntimeError(...none); });
probe("empty dict", func(): any { return RuntimeError(...{}); });
probe("two spreads", func(): any { return RuntimeError(...none, ...one); });
probe("spread then named", func(): any { return RuntimeError(...none, message: "n"); });
probe("too many", func(): any { return ValueError(...["a", "b"]); });
probe("too many mixed", func(): any { return ValueError(...one, message: "n"); });
probe("not string", func(): any { return ValueError(...[1]); });
probe("null", func(): any { return ValueError(...[null]); });
probe("dict not string", func(): any { return ValueError(...{"message": 2}); });
probe("other name", func(): any { return ValueError(...{"msg": "x"}); });
probe("extra name", func(): any { return ValueError(...{"message": "x", "code": 1}); });
probe("not spreadable", func(): any { return ValueError(...5); });
try { throw TimeoutError(...one); } catch (IOError e) { io.println("caught ${typeof(e)} ${e.message}"); }
`
	want := "Error: Error [m]\n" +
		"RuntimeError: RuntimeError [m]\n" +
		"TypeError: TypeError [d]\n" +
		"ValueError: ValueError [m]\n" +
		"IOError: IOError [d]\n" +
		"ParseError: ParseError [m]\n" +
		"MatchError: MatchError [d]\n" +
		"ImmutableError: ImmutableError [m]\n" +
		"PermissionError: PermissionError [d]\n" +
		"AssertionError: AssertionError [m]\n" +
		"FatalError: FatalError [d]\n" +
		"TimeoutError: TimeoutError [m]\n" +
		"TlsError: TlsError [d]\n" +
		"CancelledError: CancelledError [m]\n" +
		"empty: RuntimeError []\n" +
		"empty dict: RuntimeError []\n" +
		"two spreads: RuntimeError [m]\n" +
		"spread then named: RuntimeError [n]\n" +
		"too many: RuntimeError: ValueError expects zero or one argument\n" +
		"too many mixed: RuntimeError: ValueError expects zero or one argument\n" +
		"not string: RuntimeError: ValueError message must be string\n" +
		"null: RuntimeError: ValueError message must be string\n" +
		"dict not string: RuntimeError: ValueError message must be string\n" +
		"other name: RuntimeError: ValueError has no parameter msg\n" +
		"extra name: RuntimeError: ValueError has no parameter code\n" +
		"not spreadable: RuntimeError: spread argument must be a list or dict\n" +
		"caught TimeoutError m\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParitySpreadIntoParentConstructor(t *testing.T) {
	source := `import io;
func probe(string label, callable f) {
    try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); }
}
class A { int x; int y; func A(int x, int y = 5) { this.x = x; this.y = y; } }
class BL extends A { func BL(list<any> a) { parent(...a); } }
class BD extends A { func BD(dict<string, any> d) { parent(...d); } }
class O { string s; func O(int n) { this.s = "int"; } func O(string t, bool f = false) { this.s = "str ${f}"; } }
class OD extends O { func OD(dict<string, any> d) { parent(...d); } }
class OL extends O { func OL(list<any> a) { parent(...a); } }
class N { int k = 1; }
class NL extends N { func NL(list<any> a) { parent(...a); } }
class UE extends Error {}
class UL extends UE { func UL(list<any> a) { parent(...a); } }
class UD extends UE { func UD(dict<string, any> d) { parent(...d); } }
class FE extends RuntimeError { int code = 9; }
class FL extends FE { func FL(list<any> a) { parent(...a); } }
class RL extends RuntimeError { func RL(list<any> a) { parent(...a); } }
class RD extends ValueError { func RD(dict<string, any> d) { parent(...d); } }
class RM extends ValueError { func RM(list<any> a) { parent(...a, message: "m2"); } }
class RS extends RL {}
probe("list", func(): any { let b = BL([1, 2]); return [b.x, b.y]; });
probe("list default", func(): any { let b = BL([7]); return [b.x, b.y]; });
probe("list type", func(): any { return BL(["s"]).x; });
probe("list short", func(): any { return BL([]).x; });
probe("dict", func(): any { let b = BD({"y": 4, "x": 3}); return [b.x, b.y]; });
probe("dict unknown key", func(): any { let b = BD({"x": 3, "zz": 1}); return [b.x, b.y]; });
probe("overloads", func(): any { return [OD({"n": 1}).s, OD({"t": "a", "f": true}).s, OL([2]).s, OL(["q"]).s]; });
probe("no ctor empty", func(): any { return NL([]).k; });
probe("no ctor args", func(): any { return NL([1]).k; });
probe("user error", func(): any { return UL(["ue"]).message; });
probe("user error empty", func(): any { return UL([]).message; });
probe("user error type", func(): any { return UL([1]).message; });
probe("user error many", func(): any { return UL(["a", "b"]).message; });
probe("user error dict", func(): any { return UD({"message": "ued"}).message; });
probe("user error name", func(): any { return UD({"zz": "ued"}).message; });
probe("fielded", func(): any { let e = FL(["fe"]); return [e.message, e.code]; });
probe("builtin", func(): any { return RL(["sp"]).message; });
probe("builtin empty", func(): any { return RL([]).message; });
probe("builtin type", func(): any { return RL([1]).message; });
probe("builtin many", func(): any { return RL(["a", "b"]).message; });
probe("builtin dict", func(): any { return RD({"message": "dm"}).message; });
probe("builtin name", func(): any { return RD({"m": "dm"}).message; });
probe("builtin mixed", func(): any { return RM([]).message; });
probe("builtin mixed many", func(): any { return RM(["x"]).message; });
probe("inherited", func(): any { return RS(["sub"]).message; });
`
	want := "list: [1, 2]\n" +
		"list default: [7, 5]\n" +
		"list type: TypeError: A expects int for parameter 'x', got string\n" +
		"list short: RuntimeError: no matching overload for A\n" +
		"dict: [3, 4]\n" +
		"dict unknown key: [3, 5]\n" +
		"overloads: [\"int\", \"str true\", \"int\", \"str false\"]\n" +
		"no ctor empty: 1\n" +
		"no ctor args: RuntimeError: N constructor expects no arguments\n" +
		"user error: ue\n" +
		"user error empty: \n" +
		"user error type: RuntimeError: UE message must be string\n" +
		"user error many: RuntimeError: UE expects zero or one argument\n" +
		"user error dict: ued\n" +
		"user error name: RuntimeError: UE has no parameter zz\n" +
		"fielded: [\"fe\", 9]\n" +
		"builtin: sp\n" +
		"builtin empty: \n" +
		"builtin type: RuntimeError: RuntimeError message must be string\n" +
		"builtin many: RuntimeError: RuntimeError expects zero or one argument\n" +
		"builtin dict: dm\n" +
		"builtin name: RuntimeError: ValueError has no parameter m\n" +
		"builtin mixed: m2\n" +
		"builtin mixed many: RuntimeError: ValueError expects zero or one argument\n" +
		"inherited: RuntimeError: RS message must be string\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityEmptySpreadIntoConstructorlessClass(t *testing.T) {
	source := `import io;
class N { int k = 1; }
any n = N;
list<any> empty = [];
func probe(string label, callable f) {
    try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${e.message}"); }
}
probe("direct", func(): any { return N(...empty).k; });
probe("value", func(): any { return n(...empty).k; });
probe("dict", func(): any { return N(...{}).k; });
probe("args", func(): any { return N(...[1]).k; });
`
	want := "direct: 1\nvalue: 1\ndict: 1\nargs: N constructor expects no arguments\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParitySpreadIntoParentConstructorAcrossModules(t *testing.T) {
	donor := `module spdonor;
export class AE extends Error {}
export class AR extends RuntimeError {}
export class AP { int x; int y; func AP(int x, int y = 0) { this.x = x; this.y = y; } }
export class Mid extends AR { func Mid(list<any> a) { parent(...a); } }
`
	main := `import io;
import spdonor;
func probe(string label, callable f) {
    try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); }
}
class L extends spdonor.AE { func L(list<any> a) { parent(...a); } }
class LD extends spdonor.AE { func LD(dict<string, any> d) { parent(...d); } }
class LP extends spdonor.AP { func LP(list<any> a) { parent(...a); } }
class LPD extends spdonor.AP { func LPD(dict<string, any> d) { parent(...d); } }
class LR extends spdonor.AR { func LR(list<any> a) { parent(...a); } }
class LM extends spdonor.Mid {}
probe("error", func(): any { return L(["xm"]).message; });
probe("error type", func(): any { return L([1]).message; });
probe("error dict", func(): any { return LD({"message": "xmd"}).message; });
probe("error name", func(): any { return LD({"zz": "xmd"}).message; });
probe("ctor", func(): any { let p = LP([1, 2]); return [p.x, p.y]; });
probe("ctor dict", func(): any { let p = LPD({"y": 6, "x": 5}); return [p.x, p.y]; });
probe("builtin rooted", func(): any { return LR(["xr"]).message; });
probe("donor spread", func(): any { return spdonor.Mid(["mid"]).message; });
probe("inherits donor spread", func(): any { return LM(["lm"]).message; });
probe("donor class spread", func(): any { return spdonor.AR(...{"message": "direct"}).message; });
`
	want := "error: xm\n" +
		"error type: RuntimeError: AE message must be string\n" +
		"error dict: xmd\n" +
		"error name: RuntimeError: AE has no parameter zz\n" +
		"ctor: [1, 2]\n" +
		"ctor dict: [5, 6]\n" +
		"builtin rooted: xr\n" +
		"donor spread: mid\n" +
		"inherits donor spread: RuntimeError: LM message must be string\n" +
		"donor class spread: direct\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"spdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
