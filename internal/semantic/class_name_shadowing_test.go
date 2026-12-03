package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestLocalShadowingClassNameTypesCallByBinding(t *testing.T) {
	input := `class Foo {}
class Box<T> {
    T item;
    func Box(T v) { this.item = v; }
}
class Scale {
    func Scale(float f) {}
}
func viaLocal(): string {
    let Foo = func(): string { return "closure"; };
    string s = Foo();
    return Foo();
}
func viaParam(any Box): string {
    Box<int> b = Box("x");
    return "";
}
func viaHuge(): void {
    let Scale = func(int n): void {};
    Scale(1000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000);
}
func unshadowed(): string {
    string bad = Foo();
    return "";
}
`
	want := []string{
		"23:18: cannot assign Foo to string bad",
	}
	var got []string
	for _, d := range analyzeInput(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
