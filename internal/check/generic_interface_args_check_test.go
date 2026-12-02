package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckReportsMismatchedGenericInterfaceArguments(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `interface Holder<T> { func get(): T; }
interface Titled<A> extends Holder<A> {}
class IntT implements Holder<int> { func get(): int { return 1; } }
class TT implements Titled<int> { func get(): int { return 1; } }
class Sub extends IntT {}
class Raw<T> implements Holder<T> { func get(): T { return null; } }
class Wrap<Q> extends Raw<Q> {}
class Box<T> {}
class Pair<A, B> extends Box<B> {}
type HS = Holder<string>;
func takes(Holder<string> h): int { return 1; }
func gives(): Holder<string> { return IntT(); }
func generic<T>(Holder<T> h): int { return 1; }
Holder<int> ok1 = IntT();
Holder<string> bad1 = IntT();
Holder<string> bad2 = TT();
Titled<string> bad3 = TT();
Holder<string> bad4 = Sub();
HS bad5 = IntT();
Holder<string> ok2 = Raw();
Holder<string> bad6 = Raw<int>();
Holder<string> bad7 = Wrap<int>();
Holder<int> ok3 = Wrap<int>();
Holder<int> ok4 = TT();
Box<string> bad8 = Pair<string, int>();
Box<int> ok5 = Pair<string, int>();
takes(IntT());
let m = generic(IntT());
`
	_, diags := Source(file, src, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"cannot return IntT from gives returning Holder<string>",
		"cannot assign IntT to Holder<string> bad1",
		"cannot assign TT to Holder<string> bad2",
		"cannot assign TT to Titled<string> bad3",
		"cannot assign Sub to Holder<string> bad4",
		"cannot assign IntT to HS bad5",
		"cannot assign Raw<int> to Holder<string> bad6",
		"cannot assign Wrap<int> to Holder<string> bad7",
		"cannot assign Pair<string, int> to Box<string> bad8",
		"expected (Holder<string>)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in diagnostics:\n%s", want, joined)
		}
	}
	for _, unwanted := range []string{"ok1", "ok2", "ok3", "ok4", "ok5", "generic"} {
		if strings.Contains(joined, unwanted) {
			t.Fatalf("unexpected diagnostic mentioning %q:\n%s", unwanted, joined)
		}
	}
	if len(got) != 10 {
		t.Fatalf("expected 10 diagnostics, got %d:\n%s", len(got), joined)
	}
}
