package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"geblang/internal/modules"
)

func ambientDiagnostics(t *testing.T, files map[string]string, src string, lint bool) (warnings, others []string) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := Options{Lint: lint, Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main_test.gb"), src, opts)
	for _, d := range diags {
		if d.Rule == "ambient-type" {
			if d.Severity != SeverityWarning || d.Line == 0 || d.Column == 0 {
				t.Fatalf("want a positioned warning, got %+v", d)
			}
			warnings = append(warnings, d.Message)
		} else {
			others = append(others, d.Rule+": "+d.Message)
		}
	}
	return warnings, others
}

func TestAmbientType_MessageNamesTheFixForTheFile(t *testing.T) {
	const body = "func f(Request r): void {}\n"
	for name, tc := range map[string]struct{ src, want string }{
		"no import":            {body, "Request is http.Request; add 'import http;' and write http.Request"},
		"plain import":         {"import http;\n" + body, "Request is http.Request; write http.Request"},
		"aliased import":       {"import http as h;\n" + body, "Request is http.Request; write h.Request"},
		"both imports":         {"import http as a;\nimport http;\n" + body, "Request is http.Request; write http.Request"},
		"module name taken":    {"import web.http;\n" + body, "Request is http.Request; add 'from http import Request;'"},
		"variable takes name":  {"let http = 1;\n" + body, "Request is http.Request; add 'from http import Request;'"},
		"two owners":           {"func f(Pattern p): void {}\n", "Pattern is declared by pcre and re; import one and qualify it"},
		"one owner imported":   {"import re;\nfunc f(Pattern p): void {}\n", "Pattern is re.Pattern; write re.Pattern"},
		"both owners imported": {"import re;\nimport pcre;\nfunc f(Pattern p): void {}\n", "Pattern is declared by pcre and re; import one and qualify it"},
	} {
		t.Run(name, func(t *testing.T) {
			got, _ := ambientDiagnostics(t, nil, tc.src, true)

			if !slices.Equal(got, []string{tc.want}) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAmbientType_WarnsOncePerWrittenPosition(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want int
	}{
		"parameter and return": {"func f(Request r): ?Response { return null; }", 2},
		"collections":          {"dict<string, list<Response>> d = {};", 1},
		"union alias":          {"type T = Request | Response;", 2},
		"function type":        {"func f(func(Request): Response h): void {}", 2},
		"field and method":     {"class C { ?Request r = null; static func m(Response x): void {} }", 2},
		"interface method":     {"interface I { func m(Request r): Response; }", 2},
		"constraint":           {"func f<T implements LogInterface>(T x): T { return x; }", 1},
		"cast":                 {"any v = 1;\nlet r = v as ?Request;", 1},
		"instanceof":           {"any v = 1;\nlet b = v instanceof Request;", 1},
		"case names":           {"any v = 1;\nmatch (v) { case Request | Response: {} default: {} }", 2},
		"case binding":         {"any v = 1;\nmatch (v) { case Request r: {} default: {} }", 1},
		"inferred arrow":       {"import http;\nlet f = () => http.response(\"x\");", 0},
	} {
		t.Run(name, func(t *testing.T) {
			got, others := ambientDiagnostics(t, nil, tc.src+"\n", true)

			if len(got) != tc.want {
				t.Fatalf("got %d warnings %q, want %d; other diagnostics %q", len(got), got, tc.want, others)
			}
		})
	}
}

func TestAmbientType_SilentWhenTheNameHasAnotherMeaning(t *testing.T) {
	donor := map[string]string{"donor.gb": "module donor;\nexport class Request {}\n"}
	for name, src := range map[string]string{
		"qualified":        "import http;\nfunc f(http.Request r): void {}",
		"from-import":      "from http import Request;\nfunc f(Request r): void {}",
		"renamed":          "from http import Request as Rq;\nfunc f(Rq r): void {}",
		"import in a body": "func f(any v): bool {\n    from http import Request;\n    return v instanceof Request;\n}",
		"own class":        "class Request {}\nfunc f(Request r): void {}",
		"own interface":    "interface Request {}\nfunc f(Request r): void {}",
		"own enum":         "enum Result { Ok, Err }\nfunc f(Result r): void {}",
		"own alias":        "type Client = string;\nfunc f(Client c): void {}",
		"type parameter":   "class Box<Result> { func get(Result r): Result { return r; } }",
		"other module":     "from donor import Request;\nfunc f(Request r): void {}",
		"value in a case":  "let Result = 1;\nany v = 1;\nmatch (v) { case Result: {} default: {} }",
		"task and errors":  "func f(Task<int> t, ValueError e): void {}",
	} {
		t.Run(name, func(t *testing.T) {
			if got, _ := ambientDiagnostics(t, donor, src+"\n", true); len(got) != 0 {
				t.Fatalf("got unexpected warnings %q", got)
			}
		})
	}
}

func TestAmbientType_ModuleUnderTestKeepsItsPrivateName(t *testing.T) {
	files := map[string]string{"main.gb": "module main;\nclass Result {}\nfunc make(): Result { return Result(); }\n"}

	got, others := ambientDiagnostics(t, files, "module main;\nResult r = make();\n", true)

	if len(got) != 0 || len(others) != 0 {
		t.Fatalf("got warnings %q and diagnostics %q, want none", got, others)
	}
}

func TestAmbientType_NoLintIsSilent(t *testing.T) {
	if got, others := ambientDiagnostics(t, nil, "func f(Request r): void {}\n", false); len(got)+len(others) != 0 {
		t.Fatalf("got %q %q, want none", got, others)
	}
}

func TestAmbientType_FixAlsoClearsUnusedImport(t *testing.T) {
	warnings, others := ambientDiagnostics(t, nil, "import http;\nfunc f(Request r): void {}\n", true)
	if len(warnings) != 1 || len(others) != 1 {
		t.Fatalf("before the fix: got %q %q, want one of each", warnings, others)
	}

	warnings, others = ambientDiagnostics(t, nil, "import http;\nfunc f(http.Request r): void {}\n", true)

	if len(warnings)+len(others) != 0 {
		t.Fatalf("after the fix: got %q %q, want none", warnings, others)
	}
}
