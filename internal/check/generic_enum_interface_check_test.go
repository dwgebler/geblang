package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckReportsMismatchedGenericInterfaceArgumentsOnEnums(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "donor.gb", `module donor;
export interface Holder<T> { func get(): T; }
export enum Digit implements Holder<int> { One; func get(): int { return 1; } }
`)
	main := `import donor;
from donor import Holder, Digit;
interface Local<T> { func get(): T; }
interface Titled<A> extends Local<A> {}
enum E implements Local<int> { A; func get(): int { return 1; } }
enum W implements Titled<string> { X; func get(): string { return "x"; } }
enum M implements donor.Holder<string> { Y; func get(): string { return "y"; } }
enum R implements Local { Z; func get(): any { return 1; } }
func takes(Local<string> h): int { return 1; }
func gives(): Local<string> { return E.A; }
Local<string> bad1 = E.A;
Local<int> bad2 = W.X;
Titled<int> bad3 = W.X;
let n = takes(E.A);
Holder<string> bad4 = Digit.One;
Holder<int> bad5 = M.Y;
donor.Holder<int> ok8 = donor.Digit.One;
Local<int> ok1 = E.A;
Local<string> ok2 = W.X;
Titled<string> ok3 = W.X;
let ok4 = takes(W.X);
Holder<int> ok5 = Digit.One;
donor.Holder<string> ok6 = M.Y;
Local<string> ok7 = R.Z;
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"10:38: error[semantic]: cannot return E from gives returning Local<string>",
		"11:22: error[semantic]: cannot assign E to Local<string> bad1",
		"12:19: error[semantic]: cannot assign W to Local<int> bad2",
		"13:20: error[semantic]: cannot assign W to Titled<int> bad3",
		"14:9: error[semantic]: no matching overload for takes: got (E), expected (Local<string>)",
		"15:23: error[semantic]: cannot assign Digit to Holder<string> bad4",
		"16:20: error[semantic]: cannot assign M to Holder<int> bad5",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in diagnostics:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, " ok") {
		t.Fatalf("unexpected diagnostic on a matching binding:\n%s", joined)
	}
	if len(got) != 7 {
		t.Fatalf("expected 7 diagnostics, got %d:\n%s", len(got), joined)
	}
}
