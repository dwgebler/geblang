package check

import (
	"strings"
	"testing"
)

func TestCheckNullableReceiver_MissingMethodIsAnError(t *testing.T) {
	// Arrange
	src := "import url;\n" +
		"func build(?string url): string { return url.encode(\"x\"); }\n" +
		"class Box { func size(): int { return 1; } }\n" +
		"func measure(?Box box): int { return box.missing(); }\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	joined := strings.Join(diags, "\n")
	if len(diags) != 2 || !strings.Contains(joined, "string has no method encode") || !strings.Contains(joined, "Box has no method missing") {
		t.Fatalf("diagnostics %v, want the string encode and Box missing errors", diags)
	}
}

func TestCheckNullableReceiver_PresentMethodsAreNotChecked(t *testing.T) {
	// Arrange
	src := "func trim(?string s): string { return s.trim(); }\n" +
		"func has(?string s): string { return s.contains(\"a\", \"b\", \"c\") ? \"y\" : \"n\"; }\n" +
		"class Box { func size(int n): int { return n; } }\n" +
		"func measure(?Box box): int { return box.size(1, 2); }\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	if len(diags) != 0 {
		t.Fatalf("diagnostics %v, want none for methods the type has", diags)
	}
}
