package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckValidatesCallArgumentsInEveryExpressionPosition(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `interface Holder<T> { func get(): T; }
class IntH implements Holder<int> { func get(): int { return 1; } }
class Box<T> { T v; func Box(T v) { this.v = v; } }
class Wrap { func Wrap(Box<string> b) {} }
class Svc { func take(int n): int { return n; } }
func f(Box<string> b): int { return 1; }
func g(int x): int { return x; }
func strs(list<string> xs): int { return 1; }
func hold(Holder<string> h): int { return 1; }
list<int> ints = [1];
f(Box<int>(1));
let a = f(Box<int>(1));
let b = g(f(Box<int>(1)));
func r(): int { return f(Box<int>(1)); }
if (f(Box<int>(1)) > 0) {}
let c = "${f(Box<int>(1))}";
let d = func(): int { return f(Box<int>(1)); };
let e = Svc().take(strs(ints));
let w = Wrap(Box<int>(1));
int z = 0;
z = hold(IntH());
let ok1 = f(Box<string>("s"));
let ok2 = strs(["a"]);
let ok3 = Wrap(Box<string>("s"));
`
	_, diags := Source(file, src, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"main.gb:11:3: error[semantic]: f expects Box<string> for argument 1, got Box<int>",
		"main.gb:12:11: error[semantic]: f expects Box<string> for argument 1, got Box<int>",
		"main.gb:13:13: error[semantic]: f expects Box<string> for argument 1, got Box<int>",
		"main.gb:14:26: error[semantic]: f expects Box<string> for argument 1, got Box<int>",
		"main.gb:15:7: error[semantic]: f expects Box<string> for argument 1, got Box<int>",
		"main.gb:16:14: error[semantic]: f expects Box<string> for argument 1, got Box<int>",
		"main.gb:17:32: error[semantic]: f expects Box<string> for argument 1, got Box<int>",
		"main.gb:18:20: error[semantic]: no matching overload for strs: got (list<int>), expected (list<string>)",
		"main.gb:19:14: error[semantic]: Wrap expects Box<string> for argument 1, got Box<int>",
		"main.gb:21:5: error[semantic]: no matching overload for hold: got (IntH), expected (Holder<string>)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in diagnostics:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "ok1") || strings.Contains(joined, ":22:") || strings.Contains(joined, ":23:") || strings.Contains(joined, ":24:") {
		t.Fatalf("unexpected diagnostic on a valid call:\n%s", joined)
	}
	if len(got) != 10 {
		t.Fatalf("expected 10 diagnostics, got %d:\n%s", len(got), joined)
	}
}

func TestCheckSkipsShadowedFunctionNameInExpressionCalls(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `func strs(list<string> xs): int { return 1; }
func run(func strs): int {
    list<int> ints = [1];
    return strs(ints);
}
`
	_, diags := Source(file, src, classCheckOpts(dir))
	for _, d := range diags {
		if strings.Contains(d.Message, "no matching overload for strs") {
			t.Fatalf("shadowed callee was checked against the top-level function: %s", d.String())
		}
	}
}
