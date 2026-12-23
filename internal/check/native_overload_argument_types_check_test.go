package check

import (
	"strings"
	"testing"
)

func TestCheckNativeOverload_SameArgumentCount_ResultFollowsArgumentType(t *testing.T) {
	// Arrange
	src := "import http;\nimport web;\nlet app = web.new();\nlet q = http.Request({\"path\": \"/\"});\nhttp.Request r = q;\n" +
		"http.Response a = web.handle(app, r);\n" +
		"dict<string, any> b = web.handle(app, {\"path\": \"/\"});\n" +
		"func open(any q): any { return web.handle(app, q); }\n" +
		"http.Response c = web.handle(app, {\"path\": \"/\"});\n" +
		"dict<string, any> d = web.handle(app, r);\n" +
		"web.handle(app, 5);\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	want := []string{"to http.Response c", "cannot assign http.Response to dict<string, any> d", "for parameter 'request', got int"}
	if len(diags) != len(want) {
		t.Fatalf("diagnostics %v, want %d", diags, len(want))
	}
	for i := range want {
		if !strings.Contains(diags[i], want[i]) {
			t.Fatalf("diagnostic %q, want it to contain %q", diags[i], want[i])
		}
	}
}

func TestCheckNativeOverload_CallTooShortForClassForm_IsLeftToRunTime(t *testing.T) {
	// Arrange
	src := "import secureRandom;\nsecureRandom.choice(1);\nsecureRandom.randomInt(\"a\", 2);\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	if len(diags) != 0 {
		t.Fatalf("diagnostics %v, want none", diags)
	}
}

func TestCheckNativeOverload_ClassArgument_IsMatchedByItsType(t *testing.T) {
	// Arrange
	src := "import http;\nimport web;\nimport web.http as wh;\nlet app = web.new();\n" +
		"class Mine extends http.Request { func Mine() { parent({}); } }\nclass Other {}\nclass Request {}\n" +
		"http.Response a = web.handle(app, Mine());\n" +
		"web.handle(app, wh.Request({\"path\": \"/\"}));\n" +
		"web.handle(app, Other());\n" +
		"web.handle(app, Request());\n" +
		"dict<string, any> d = web.handle(app, Mine());\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	want := []string{"got wh.Request", "got Other", "got Request", "cannot assign http.Response to dict<string, any> d"}
	if len(diags) != len(want) {
		t.Fatalf("diagnostics %v, want %d", diags, len(want))
	}
	for i := range want {
		if !strings.Contains(diags[i], want[i]) {
			t.Fatalf("diagnostic %q, want it to contain %q", diags[i], want[i])
		}
	}
}

func TestCheckNativeOverload_ArgumentMayFitSeveralForms_ResultStaysOpen(t *testing.T) {
	// Arrange
	src := "import http;\nimport web;\nlet app = web.new();\n" +
		"func a(http.Request|dict<string, any> q): http.Response { return web.handle(app, q); }\n" +
		"func b(http.Request|dict<string, any> q): dict<string, any> { return web.handle(app, q); }\n" +
		"func c(?http.Request q): http.Response { return web.handle(app, q); }\n" +
		"func d(any q): dict<string, any> { return web.handle(app, q); }\n" +
		"func e<T>(T q): http.Response { return web.handle(app, q); }\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	if len(diags) != 0 {
		t.Fatalf("diagnostics %v, want none", diags)
	}
}
