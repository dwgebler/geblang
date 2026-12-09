package bytecode_test

import "testing"

func TestNativeObjectTypeAnnotations_AgreeOnBothBackends(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, t.TempDir(), `import io;
import complex;
import stats;
import strbuilder;
import secureRandom;
import http;
complex.Complex c = complex.of(1.0f, 2.0f);
stats.Distribution d = stats.normal(0.0f, 1.0f);
strbuilder.StringBuilder b = strbuilder.new("x");
secureRandom.SecureRandomSession s = secureRandom.openSession();
?http.StreamResponse r = null;
io.println("${c instanceof complex.Complex} ${d instanceof stats.Distribution} ${b instanceof strbuilder.StringBuilder} ${s instanceof secureRandom.SecureRandomSession} ${r == null}");
func take(strbuilder.StringBuilder sb): string { return strbuilder.build(sb); }
io.println(take(b));
any wrong = c;
try { stats.Distribution bad = wrong; } catch (Error e) { io.println(e.message); }
try { take(wrong); } catch (Error e) { io.println(e.message); }
`)

	want := "true true true true true\nx\ntype error: cannot assign complex.Complex to stats.Distribution\n" +
		"take expects strbuilder.StringBuilder for parameter 'sb', got complex.Complex\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
