package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityAssertThrowsAcceptsEveryCallableAndRejectsTheRest(t *testing.T) {
	dir := t.TempDir()
	donor := `module throwscall.donor;

export class Explodes {
    func Explodes() { throw ValueError("imported ctor"); }
}
`
	if err := os.MkdirAll(filepath.Join(dir, "throwscall"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "throwscall", "donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import test;
import throwscall.donor as donor;

class Boom {
    func Boom() { throw ValueError("ctor"); }
}
class Fine {}
class Invoker {
    func __invoke(): void { throw ValueError("invoked"); }
}
class Holder {
    func explode(): void { throw ValueError("method"); }
}
class Probe extends test.Test {}

let probe = Probe();
func run(string label, callable body): void {
    try {
        body();
        io.println(label + " ok");
    } catch (AssertionError e) {
        io.println(label + " assertion: " + e.message);
    } catch (Error e) {
        io.println(label + " error: " + e.message);
    }
}

any notCallable = 5;
any wrongMessage = 7;
run("class", () => { probe.assertThrows(Boom, "ctor"); });
run("class of", () => { probe.assertThrowsOf(Boom, ValueError, "ctor"); });
run("imported class", () => { probe.assertThrowsOf(donor.Explodes, ValueError, "imported ctor"); });
run("quiet class", () => { probe.assertThrows(Fine); });
run("invokable", () => { probe.assertThrows(Invoker(), "invoked"); });
run("bound method", () => { probe.assertThrowsOf(Holder().explode, ValueError, "method"); });
run("closure", () => { probe.assertThrows(() => { throw ValueError("closure"); }, "closure"); });
run("not callable", () => { probe.assertThrows(notCallable); });
run("not callable of", () => { probe.assertThrowsOf("text", ValueError); });
run("callable checked first", () => { probe.assertThrows(notCallable, wrongMessage); });
run("bad message", () => { probe.assertThrows(() => { throw ValueError("x"); }, wrongMessage); });
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "class ok\nclass of ok\nimported class ok\n" +
		"quiet class assertion: expected callable to throw, but it returned normally\n" +
		"invokable ok\nbound method ok\nclosure ok\n" +
		"not callable error: Test.assertThrows expects a callable as the first argument\n" +
		"not callable of error: Test.assertThrowsOf expects a callable as the first argument\n" +
		"callable checked first error: Test.assertThrows expects a callable as the first argument\n" +
		"bad message error: Test.assertThrows: second argument must be a string substring\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
