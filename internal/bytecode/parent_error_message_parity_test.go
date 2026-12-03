package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityParentIntoConstructorLessErrorClass(t *testing.T) {
	source := `import io;
class B0 extends Error {}
class S1 extends B0 { func S1() { parent("one"); } }
class S2 extends B0 { func S2() { parent(message: "two"); } }
class A0 extends Error { func A0() { io.println("A0()"); parent("anc"); } }
class B1 extends A0 { int f = 1; }
class S3 extends B1 { int g = 2; func S3() { parent("three"); } }
class S4 extends B1 { func S4() { parent(); } }
class S5 extends B0 { func S5(any m) { parent(m); } }
class S6 extends B0 { func S6() { parent("a", "b"); } }
class S7 extends Error { func S7(any m) { parent(m); } }
class S8 extends Error { func S8() { parent("a", "b"); } }
class S9 extends Error { func S9() { parent(message: "nine"); } }
class S10 extends B0 { func S10(string m) { parent(m); } }
class S11 extends S10 {}
class S12 extends B1 { func S12(any m) { parent(m); } }
class S13 extends RuntimeError { func S13() { parent(); } }
func probe(string label, callable f) {
    try { any e = f(); io.println("${label}: ${typeof(e)} [${e.message}]"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); }
}
probe("S1", func(): any { return S1(); });
probe("S2", func(): any { return S2(); });
any s3 = S3();
io.println([s3.message, s3.f, s3.g]);
probe("S4", func(): any { return S4(); });
probe("S5", func(): any { return S5(5); });
probe("S5 null", func(): any { return S5(null); });
probe("S5 ok", func(): any { return S5("five"); });
probe("S6", func(): any { return S6(); });
probe("S7", func(): any { return S7(5); });
probe("S8", func(): any { return S8(); });
probe("S9", func(): any { return S9(); });
probe("S11", func(): any { return S11("eleven"); });
probe("S12", func(): any { return S12(5); });
probe("S13", func(): any { return S13(); });
any cls = S1;
probe("value", func(): any { return cls(); });
try { throw S3(); } catch (B1 e) { io.println("caught ${typeof(e)} [${e.message}] ${e instanceof B0} ${e instanceof A0}"); }
`
	want := "S1: S1 [one]\n" +
		"S2: S2 [two]\n" +
		"A0()\n[\"three\", 1, 2]\n" +
		"A0()\nS4: S4 [anc]\n" +
		"S5: RuntimeError: B0 message must be string\n" +
		"S5 null: RuntimeError: B0 message must be string\n" +
		"S5 ok: S5 [five]\n" +
		"S6: RuntimeError: B0 expects zero or one argument\n" +
		"S7: RuntimeError: Error message must be string\n" +
		"S8: RuntimeError: Error expects zero or one argument\n" +
		"S9: S9 [nine]\n" +
		"S11: S11 [eleven]\n" +
		"S12: RuntimeError: B1 message must be string\n" +
		"S13: S13 []\n" +
		"value: S1 [one]\n" +
		"A0()\ncaught S3 [three] false true\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityParentIntoImportedConstructorLessErrorClass(t *testing.T) {
	donor := `module pemdonor;
import io;
export class PA extends Error { func PA() { io.println("PA()"); parent("pa"); } }
export class PB extends Error {}
export class PF extends PA { int code = 4; }
export class PN {}
`
	main := `import io;
import pemdonor;
from pemdonor import PF;
class S1 extends pemdonor.PB { func S1() { parent("one"); } }
class S2 extends pemdonor.PB { func S2() { parent(message: "two"); } }
class S3 extends PF { func S3(any m) { parent(m); } }
class S4 extends pemdonor.PB { func S4() { parent("a", "b"); } }
class S5 extends PF { func S5() { parent(); } }
class S6 extends pemdonor.PN { func S6() { parent("x"); } }
class S7 extends pemdonor.PB { func S7() { parent(msg: "x"); } }
class L1 extends pemdonor.PB {}
class S8 extends L1 { func S8() { parent("eight"); } }
func probe(string label, callable f) {
    try { any e = f(); io.println("${label}: ${typeof(e)} [${e.message}]"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); }
}
probe("S1", func(): any { return S1(); });
probe("S2", func(): any { return S2(); });
any s3 = S3("three");
io.println([s3.message, s3.code]);
probe("S3 bad", func(): any { return S3(5); });
probe("S4", func(): any { return S4(); });
probe("S5", func(): any { return S5(); });
probe("S6", func(): any { return S6(); });
probe("S7", func(): any { return S7(); });
probe("S8", func(): any { return S8(); });
`
	want := "S1: S1 [one]\n" +
		"S2: S2 [two]\n" +
		"PA()\n[\"three\", 4]\n" +
		"S3 bad: RuntimeError: PF message must be string\n" +
		"S4: RuntimeError: PB expects zero or one argument\n" +
		"PA()\nS5: S5 [pa]\n" +
		"S6: RuntimeError: PN constructor expects no arguments\n" +
		"S7: RuntimeError: PB has no parameter msg\n" +
		"S8: S8 [eight]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"pemdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityParentErrorMessageLiteralRejected(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"class B0 extends Error {}\nclass S extends B0 { func S() { parent(5); } }\nS();\n", "B0 message must be string"},
		{"class S extends Error { func S() { parent(message: true); } }\nS();\n", "Error message must be string"},
		{"class B0 extends Error {}\nclass S extends B0 { func S() { parent(msg: \"x\"); } }\nS();\n", "B0 has no parameter msg"},
		{"class S extends Error { func S() { parent(msg: \"x\"); } }\nS();\n", "Error has no parameter msg"},
	} {
		_, _, evErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), tc.source)
		if evErr == nil || vmErr == nil || !strings.Contains(evErr.Error(), tc.want) || !strings.Contains(vmErr.Error(), tc.want) {
			t.Fatalf("%q: evaluator %v, vm %v, want %q", tc.source, evErr, vmErr, tc.want)
		}
	}
}
