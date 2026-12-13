package formatter_test

import "testing"

func TestFormatKeepsSignatureTypesAsWritten(t *testing.T) {
	src := `type IntFn = callable(int n): int;

class Box {
    func(int): int step;
    static ?function(string label) hook = null;

    func make(): func(int a): int | string {
        return this.step;
    }
}

func apply(int a, func(int a, string b): bool callback, list<func(): void> later): bool {
    func(int): int twice = func(int x): int { return x * 2; };
    any c = callback as func(int, string): bool;
    return callback(a, "x");
}
`
	got := roundtrip(t, src)

	parseOK(t, got)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

func TestFormatNormalizesSignatureTypeSpacing(t *testing.T) {
	src := "func  (int a,string b ) :bool cb = null;\n"

	got := roundtrip(t, src)

	if want := "func(int a, string b): bool cb = null;\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
