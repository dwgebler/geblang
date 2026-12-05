package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const assertThrowsOfDonor = `module throwsof.donor;

export class QuotaError extends RuntimeError {}

export class HardQuotaError extends QuotaError {}

export func exceed(): void {
    throw HardQuotaError("over quota");
}
`

const assertThrowsOfSource = `import io;
import test;
import throwsof.donor as donor;

class ParseFailure extends ValueError {}
class StrictParseFailure extends ParseFailure {}
class LocalQuotaError extends donor.QuotaError {}
class Probe extends test.Test {}

let probe = Probe();
func check(string label, callable fn, any cls): void {
    try {
        probe.assertThrowsOf(fn, cls);
        io.println(label + " ok");
    } catch (AssertionError e) {
        io.println(label + " mismatch");
    } catch (Error e) {
        io.println(label + " error " + e.message);
    }
}

check("builtin", () => { throw ValueError("v"); }, ValueError);
check("immutable", () => { throw ImmutableError("i"); }, ImmutableError);
check("builtin parent", () => { throw ValueError("v"); }, Error);
check("user", () => { throw ParseFailure("p"); }, ParseFailure);
check("subclass as parent", () => { throw StrictParseFailure("s"); }, ParseFailure);
check("subclass as builtin", () => { throw StrictParseFailure("s"); }, ValueError);
check("imported", () => { donor.exceed(); }, donor.HardQuotaError);
check("imported parent", () => { donor.exceed(); }, donor.QuotaError);
check("imported by name", () => { donor.exceed(); }, "QuotaError");
check("local sub of imported", () => { throw LocalQuotaError("l"); }, donor.QuotaError);
check("local sub of imported builtin", () => { throw LocalQuotaError("l"); }, RuntimeError);
check("mismatch", () => { throw ValueError("v"); }, ParseFailure);
check("imported mismatch", () => { throw ParseFailure("p"); }, donor.QuotaError);
`

func TestParityAssertThrowsOfAcceptsClassValues(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "throwsof"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "throwsof", "donor.gb"), []byte(assertThrowsOfDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, assertThrowsOfSource)
	want := "builtin ok\nimmutable ok\nbuiltin parent ok\nuser ok\nsubclass as parent ok\nsubclass as builtin ok\nimported ok\nimported parent ok\nimported by name ok\nlocal sub of imported ok\nlocal sub of imported builtin ok\nmismatch mismatch\nimported mismatch mismatch\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
