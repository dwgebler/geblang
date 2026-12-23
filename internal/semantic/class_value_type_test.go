package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestClassValuesAreNotInstancesOfTheirClass(t *testing.T) {
	// Arrange
	input := `class Root {}
class Base extends Root {
    static func make(): Base { return Base(); }
}
class Holder {
    func Holder(?Base b = null) {}
    func take(Base b): void {}
}
func takeBase(Base b): string { return "b"; }
func takeRoot(Root r): string { return "r"; }
func takeAny(any v): string { return "a"; }
func takeT<T>(T v): string { return "t"; }
func build(): Base { return Base; }
let cls = Base;
takeBase(Base);
takeRoot(Base);
takeBase(cls);
Holder(Base);
Base b = Base;
list<Base> bs = [Base];
takeAny(Base);
takeT(Base);
takeBase(Base());
takeBase(Base.make());
any held = cls;
Base made = cls();
`
	want := []string{
		"13:29: cannot return class from build returning Base",
		"15:10: takeBase expects Base for parameter 'b', got class",
		"16:10: takeRoot expects Root for parameter 'r', got class",
		"17:10: takeBase expects Base for parameter 'b', got class",
		"18:8: Holder expects ?Base for parameter 'b', got class",
		"19:10: cannot assign class to Base b",
		"20:18: cannot use class as Base element of list bs",
		"20:17: cannot assign list<class> to list<Base> bs",
	}

	// Act
	var got []string
	for _, d := range analyzeWithMethodChecks(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}

	// Assert
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
