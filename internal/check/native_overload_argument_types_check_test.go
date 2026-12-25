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

func TestCheckNativeOverload_ArgumentOfUnknownType_ResultStaysOpen(t *testing.T) {
	// Arrange
	src := "import http;\nimport web;\nlet app = web.new();\n" +
		"func a(any q): dict<string, any> { return web.handle(app, q); }\n" +
		"func b<T>(T q): http.Response { return web.handle(app, q); }\n" +
		"func c(http.Request|any q): http.Response { return web.handle(app, q); }\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	if len(diags) != 0 {
		t.Fatalf("diagnostics %v, want none", diags)
	}
}

func TestCheckNativeOverload_UnionArgument_ResultCoversEveryMember(t *testing.T) {
	// Arrange
	src := "import http;\nimport web;\nlet app = web.new();\n" +
		"func a(http.Request|dict<string, any> q): http.Response { return web.handle(app, q); }\n" +
		"func b(http.Request|dict<string, any> q): dict<string, any> { return web.handle(app, q); }\n" +
		"func c(http.Request|dict<string, any> q): http.Response|dict<string, any> { return web.handle(app, q); }\n" +
		"func d(?http.Request q): http.Response { return web.handle(app, q); }\n" +
		"func e(?http.Request q): dict<string, any> { return web.handle(app, q); }\n" +
		"func f(http.Request|string q): http.Response { return web.handle(app, q); }\n" +
		"func g(http.Request|dict<string, any> q): void { http.Response r = web.handle(app, q); any s = web.handle(app, q); }\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	both := "http.Response | dict<string, any>"
	want := []string{"cannot return " + both + " from a", "cannot return " + both + " from b", "cannot return http.Response from e", "cannot assign " + both + " to http.Response r"}
	if len(diags) != len(want) {
		t.Fatalf("diagnostics %v, want %d", diags, len(want))
	}
	for i := range want {
		if !strings.Contains(diags[i], want[i]) {
			t.Fatalf("diagnostic %q, want it to contain %q", diags[i], want[i])
		}
	}
}

func TestCheckNativeOverload_UnionFromACall_ResultCoversEveryMember(t *testing.T) {
	// Arrange
	src := "import http;\nimport web;\nlet app = web.new();\ntype Input = http.Request|dict<string, any>;\n" +
		"func choose(): http.Request|dict<string, any> { return {\"path\": \"/\"}; }\n" +
		"func named(): Input { return {\"path\": \"/\"}; }\n" +
		"func maybe(): ?http.Request { return null; }\n" +
		"func open(): http.Request|any { return null; }\n" +
		"class Source {\n    func pick(): http.Request|dict<string, any> { return {\"path\": \"/\"}; }\n    static func fixed(): http.Request|dict<string, any> { return {\"path\": \"/\"}; }\n}\n" +
		"func a(): http.Response { return web.handle(app, choose()); }\n" +
		"func b(Source s): http.Response { return web.handle(app, s.pick()); }\n" +
		"func c(): dict<string, any> { return web.handle(app, Source.fixed()); }\n" +
		"func d(): http.Response { return web.handle(app, named()); }\n" +
		"func e(): http.Response { return web.handle(app, maybe()); }\n" +
		"func f(): http.Response { return web.handle(app, open()); }\n" +
		"func g(): http.Response|dict<string, any> { return web.handle(app, choose()); }\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	both := "cannot return http.Response | dict<string, any> from "
	want := []string{both + "a", both + "b", both + "c", both + "d"}
	if len(diags) != len(want) {
		t.Fatalf("diagnostics %v, want %d", diags, len(want))
	}
	for i := range want {
		if !strings.Contains(diags[i], want[i]) {
			t.Fatalf("diagnostic %q, want it to contain %q", diags[i], want[i])
		}
	}
}

func TestCheckNativeOverload_ClassArgument_IsIdentifiedByItsDeclaringModule(t *testing.T) {
	for _, imports := range []string{"import http as native;\nimport web.http as http;\n", "import web.http as http;\nimport http as native;\n"} {
		// Arrange
		src := imports + "import web;\nfrom http import Response as Reply, Request as Ask;\nlet app = web.new();\n" +
			"class Page extends native.Response { func Page() { parent(\"x\", 200); } }\nclass Mine extends Ask { func Mine() { parent({}); } }\nclass Deep extends Mine { func Deep() { parent(); } }\n" +
			"web.handle(app, native.Request({\"path\": \"/\"}));\nweb.handle(app, Ask({}));\nweb.handle(app, Deep());\n" +
			"web.handle(app, http.Request({\"path\": \"/\"}));\nweb.handle(app, native.Response(\"x\", 200));\nweb.handle(app, Page());\nweb.handle(app, Reply(\"x\", 200));\n"

		// Act
		diags := narrowingDiagnostics(t, src)

		// Assert
		want := []string{"got http.Request", "got native.Response", "got Page", "got Reply"}
		if len(diags) != len(want) {
			t.Fatalf("diagnostics %v, want %d", diags, len(want))
		}
		for i := range want {
			if !strings.Contains(diags[i], want[i]) {
				t.Fatalf("diagnostic %q, want it to contain %q", diags[i], want[i])
			}
		}
	}
}

func TestCheckNativeOverload_OverloadsReturningDifferentUnions_AreLeftToRunTimeInAnyOrder(t *testing.T) {
	// Arrange
	text := "    func pick(string s): http.Request|string { return http.Request({\"path\": s}); }\n"
	number := "    func pick(int n): dict<string, any>|string { return {\"path\": \"/\"}; }\n"
	for _, methods := range []string{text + number, number + text} {
		src := "import http;\nimport web;\nclass Src {\n" + methods + "}\nlet app = web.new();\nlet src = Src();\n" +
			"func open(): http.Response { return web.handle(app, src.pick(\"ok\")); }\n"

		// Act
		diags := narrowingDiagnostics(t, src)

		// Assert
		if len(diags) != 0 {
			t.Fatalf("diagnostics %v, want none for %s", diags, methods)
		}
	}
}

func TestCheckNativeOverload_UnionsWithAnAliasedMember_AreLeftToRunTimeInAnyOrder(t *testing.T) {
	// Arrange
	text := "    func pick(string s): dict<string, any>|http.Request { return {\"path\": s}; }\n"
	number := "    func pick(int n): PageRequest|http.Request { return http.Request({\"path\": \"/\"}); }\n"
	for _, methods := range []string{text + number, number + text} {
		src := "import http;\nimport web;\ntype PageRequest = http.Request;\nclass Src {\n" + methods + "}\nlet app = web.new();\nlet src = Src();\n" +
			"func open(): dict<string, any> { return web.handle(app, src.pick(\"/\")); }\n"

		// Act
		diags := narrowingDiagnostics(t, src)

		// Assert
		if len(diags) != 0 {
			t.Fatalf("diagnostics %v, want none for %s", diags, methods)
		}
	}
}
