package semantic_test

import (
	"strings"
	"testing"

	"geblang/internal/semantic"
)

func cloneHookErrors(t *testing.T, input string) []string {
	t.Helper()
	var out []string
	for _, d := range analyzeInput(t, input) {
		if d.Severity == semantic.SeverityError && strings.Contains(d.Message, "__clone") {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestCloneHookSignaturesAccepted(t *testing.T) {
	input := `class A {
    func A() {}
    func __clone(): void {}
}
class B {
    func B() {}
    func __clone(B original) {}
}
export class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func __clone(Box<T> original): void {}
}
interface I {
    func __clone(): void {}
}
export interface J {
    func __clone(J original): void;
}
`
	if errs := cloneHookErrors(t, input); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestCloneHookSignaturesRejected(t *testing.T) {
	cases := map[string]string{
		"static":         "class A {\n    func A() {}\n    static func __clone(): void {}\n}\n",
		"return type":    "class A {\n    func A() {}\n    func __clone(): int { return 1; }\n}\n",
		"wrong type":     "class A {\n    func A() {}\n    func __clone(int x): void {}\n}\n",
		"nullable":       "class A {\n    func A() {}\n    func __clone(?A original): void {}\n}\n",
		"default":        "class A {\n    func A() {}\n    func __clone(A original = null): void {}\n}\n",
		"variadic":       "class A {\n    func A() {}\n    func __clone(A ... originals): void {}\n}\n",
		"two params":     "class A {\n    func A() {}\n    func __clone(A original, int n): void {}\n}\n",
		"both forms":     "class A {\n    func A() {}\n    func __clone(): void {}\n    func __clone(A original): void {}\n}\n",
		"exported class": "export class A {\n    func A() {}\n    func __clone(): string { return \"\"; }\n}\n",
		"interface":      "interface I {\n    func __clone(int n): void {}\n}\n",
		"interface sig":  "interface I {\n    func __clone(): int;\n}\n",
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			if errs := cloneHookErrors(t, input); len(errs) != 1 {
				t.Fatalf("want one __clone error, got %v", errs)
			}
		})
	}
}
