package check

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestCheckCall_WrongArgumentBesideOneKnownOnlyAtRunTime_IsReported(t *testing.T) {
	for _, tc := range []struct{ name, call, want string }{
		{"imported overloads, unrelated class", "router.handle(r, Other());", "no matching overload for router.handle: got (any, Other)"},
		{"imported overloads, number", "router.handle(r, 5);", "no matching overload for router.handle: got (any, int)"},
		{"imported overloads, named", "router.handle(router: r, request: 5);", "no matching overload for router.handle: got (router: any, request: int)"},
		{"imported function", "router.mountWithOptions(r, 1, 2);", "router.mountWithOptions expects dict<string, any> for parameter 'options', got int"},
		{"method", "Other().take(r, \"s\");", "Other.take expects int for parameter 'n', got string"},
		{"static method", "Other.make(r, \"s\");", "Other.make expects int for parameter 'n', got string"},
		{"imported overloads, request", "router.handle(r, http.Request({\"path\": \"/\"}));", ""},
		{"imported overloads, dict", "router.handle(r, {\"path\": \"/\"});", ""},
		{"imported overloads, unknown", "router.handle(r, r);", ""},
		{"method, float from an integer literal", "Other().scale(r, 2);", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			dir := t.TempDir()
			src := "import http;\nimport web.router as router;\nclass Other {\n" +
				"    func take(any a, int n): void {}\n    func scale(any a, float f): void {}\n    static func make(any a, int n): void {}\n}\n" +
				"any r = router.newRouter();\n" + tc.call + "\nhttp.Request({\"path\": \"/\"});\n"

			// Act
			_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))

			// Assert
			if tc.want == "" && hasError(diags) {
				t.Fatalf("valid call rejected: %v", diags)
			}
			if tc.want != "" && !slices.ContainsFunc(diags, func(d Diagnostic) bool { return d.Message == tc.want }) {
				t.Fatalf("missing %q in %v", tc.want, diags)
			}
		})
	}
}
