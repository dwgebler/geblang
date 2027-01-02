package check

import (
	"strings"
	"testing"
)

func TestCheckAcceptsCataloguedNativeClassMethods(t *testing.T) {
	cases := map[string]string{
		"inferred result": "import process;\nlet r = process.run(\"true\", []);\nbool ok = r.isOk() && r.code() == 0 && r.stdout() == r.stderr() && !r.timedOut();\n",
		"typed alias":     "import process as p;\np.Result r = p.run(\"true\", []);\nbool ok = r.isOk();\n",
		"process":         "import process;\nlet s = process.start(\"cat\", []);\ns.write(\"x\");\ns.closeStdin();\nint code = s.wait();\n",
		"chained":         "import process;\nbool ok = process.run(\"true\", []).isOk();\n",
		"http client":     "import http;\nlet c = http.newClient({});\nc.fetchAll([]);\n",
		"any receiver":    "import process;\nany r = process.run(\"true\", []);\nr.whatever();\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diags := narrowingDiagnostics(t, src)

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}

func TestCheckRejectsUnknownNativeClassMethods(t *testing.T) {
	cases := map[string][2]string{
		"inferred result": {"import process;\nlet r = process.run(\"true\", []);\nr.ok();\n", "process.Result has no method ok"},
		"typed":           {"import process;\nprocess.Result r = process.run(\"true\", []);\nr.ok();\n", "process.Result has no method ok"},
		"alias":           {"import process as p;\np.run(\"true\", []).ok();\n", "p.Result has no method ok"},
		"process":         {"import process;\nprocess.start(\"cat\", []).terminate();\n", "process.Process has no method terminate"},
		"http builder":    {"import http;\nlet b = http.request(\"http://x/\");\nb.nope();\n", "http.Builder has no method nope"},
		"in a function":   {"import process;\nfunc f(): bool {\n    let r = process.run(\"true\", []);\n    return r.ok();\n}\n", "process.Result has no method ok"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := narrowingDiagnostics(t, c[0])

			if len(diags) != 1 || !strings.Contains(diags[0], c[1]) {
				t.Fatalf("diagnostics %v, want one containing %q", diags, c[1])
			}
		})
	}
}

func TestCheckNativeClassTypesMatchAcrossImportAliases(t *testing.T) {
	src := "import process;\nimport process as p;\np.Result a = process.run(\"true\", []);\nprocess.Result b = a;\np.Result c = b;\nprocess.Result d = p.run(\"true\", []);\n"

	diags := narrowingDiagnostics(t, src)

	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
}

func TestCheckNativeClassAliasStillRejectsADifferentClass(t *testing.T) {
	src := "import process as p;\nimport http;\np.Result r = p.run(\"true\", []);\nhttp.Client c = r;\n"

	diags := narrowingDiagnostics(t, src)

	if len(diags) != 1 || !strings.Contains(diags[0], "cannot assign p.Result to http.Client") {
		t.Fatalf("diagnostics %v, want one p.Result to http.Client mismatch", diags)
	}
}

func TestCheckTypesOnlyTheOverloadTheArgumentsSelect(t *testing.T) {
	cases := map[string]string{
		"request form":      "import http;\nlet r = http.request(\"GET\", \"http://x/\", null);\nint s = r.status();\n",
		"request annotated": "import http;\nhttp.Response r = http.request(\"GET\", \"http://x/\", null, {});\n",
		"body kinds":        "import http;\nimport io;\nfunc send(http.Client c, http.Builder b, any x): void {\n    for (body in [null, \"s\", bytes.fromList([0, 255]), io.memory(\"m\"), x]) { c.post(\"/\", body); b.withBody(body); b.body(body); }\n    c.post(\"/\", bytes.fromList([1]));\n    c.postAsync(\"/\", null);\n    b.withBody(null).withBody(io.memory(\"m\"));\n}\n",
		"named arguments":   "import http;\nlet r = http.request(url: \"http://x/\");\nr.status();\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diags := narrowingDiagnostics(t, src)

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}
