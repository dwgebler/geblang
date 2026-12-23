package lsp

import (
	"strings"
	"testing"
)

const nestedSiblingSource = `func helper(string s): string { return s; }

func outer(): string {
    func first(): string {
        return helper(1) + second();
    }
    func helper(int n): string { return "n"; }
    func second(): string { return "s"; }
    return first();
}

if (true) {
    func top1(): string { return top2(); }
    func top2(): string { return "t"; }
}
`

func positionOf(t *testing.T, source, lineText, word string, nth int) (int, int) {
	t.Helper()
	for i, line := range strings.Split(source, "\n") {
		if strings.Contains(line, lineText) {
			col := -1
			for n := 0; n <= nth; n++ {
				next := strings.Index(line[col+1:], word)
				if next < 0 {
					t.Fatalf("%q not in %q", word, line)
				}
				col += next + 1
			}
			return i, col
		}
	}
	t.Fatalf("line %q not found", lineText)
	return 0, 0
}

func TestLocalDefinition_LaterSiblingNestedFunction_ResolvesToSibling(t *testing.T) {
	cases := []struct{ name, useLine, word, defLine string }{
		{"later sibling", "helper(1) + second()", "second", "func second(): string"},
		{"shadowed top-level", "helper(1) + second()", "helper", "func helper(int n)"},
		{"top-level block sibling", "func top1()", "top2", "func top2()"},
	}
	for _, tc := range cases {
		// Arrange
		line, col := positionOf(t, nestedSiblingSource, tc.useLine, tc.word, 0)
		wantLine, wantCol := positionOf(t, nestedSiblingSource, tc.defLine, tc.word, 0)

		// Act
		r, ok := localDefinition(nestedSiblingSource, line, col, tc.word, "")

		// Assert
		if !ok || r.Start.Line != wantLine || r.Start.Character != wantCol {
			t.Errorf("%s: definition %+v ok=%v, want line %d col %d", tc.name, r, ok, wantLine, wantCol)
		}
	}
}

func TestHover_NestedFunctionShadowingTopLevel_ShowsNestedSignature(t *testing.T) {
	// Arrange
	line, col := positionOf(t, nestedSiblingSource, "helper(1) + second()", "helper", 0)

	// Act
	content := hoverContent(nestedSiblingSource, line, col)

	// Assert
	if !strings.Contains(content, "func helper(n: int): string") {
		t.Fatalf("hover %q, want the nested helper signature", content)
	}
}

func TestHover_LaterSiblingNestedFunction_ShowsItsSignature(t *testing.T) {
	cases := []struct{ useLine, word, want string }{
		{"helper(1) + second()", "second", "func second(): string"},
		{"func top1()", "top2", "func top2(): string"},
	}
	for _, tc := range cases {
		// Arrange
		line, col := positionOf(t, nestedSiblingSource, tc.useLine, tc.word, 0)

		// Act
		content := hoverContent(nestedSiblingSource, line, col)

		// Assert
		if !strings.Contains(content, tc.want) {
			t.Errorf("hover %q, want %q", content, tc.want)
		}
	}
}

func TestHover_TopLevelFunctionOutsideNestedShadow_ShowsTopLevelSignature(t *testing.T) {
	// Arrange
	line, col := positionOf(t, nestedSiblingSource, "func helper(string s)", "helper", 0)

	// Act
	content := hoverContent(nestedSiblingSource, line, col)

	// Assert
	if !strings.Contains(content, "func helper(s: string): string") {
		t.Fatalf("hover %q, want the top-level helper signature", content)
	}
}
