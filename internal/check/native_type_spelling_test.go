package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

func spellingErrors(t *testing.T, donor, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	program := parser.New(lexer.New(src)).ParseProgram()
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	var out []string
	for _, d := range CrossModuleAnalysis(filepath.Join(dir, "main.gb"), program, opts) {
		if d.Severity == SeverityError {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestNativeTypeSpelling_OverloadsDifferingOnlyInSpellingAreDuplicates(t *testing.T) {
	for name, src := range map[string]string{
		"bare":      "import http;\nfunc f(Request r): int { return 1; }\nfunc f(http.Request r): int { return 2; }\n",
		"aliased":   "import http;\nimport http as h;\nfunc f(h.Request r): int { return 1; }\nfunc f(http.Request r): int { return 2; }\n",
		"renamed":   "import http;\nfrom http import Request as Rq;\nfunc f(list<Rq> r): int { return 1; }\nfunc f(list<http.Request> r): int { return 2; }\n",
		"in method": "import http;\nclass C { func f(Request r): int { return 1; } func f(http.Request r): int { return 2; } }\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := spellingErrors(t, "", src)

			if len(got) != 1 || !strings.Contains(got[0], "duplicate overload") {
				t.Fatalf("got %q, want one duplicate overload error", got)
			}
		})
	}
}

func TestNativeTypeSpelling_MessagesKeepTheWrittenName(t *testing.T) {
	got := spellingErrors(t, "", "import http;\nfrom http import Request as Rq;\nhttp.Response r = http.Response(\"x\", 200);\nlist<Rq> l = [r];\nRq q = r;\n")

	if len(got) != 2 || !strings.Contains(got[1], "cannot assign http.Response to Rq") {
		t.Fatalf("got %q", got)
	}
}

func TestNativeTypeSpelling_AnotherModulesNamesKeepTheirOwnMeaning(t *testing.T) {
	const donor = `import http;
export class Client { }
export func use(Client c): Client { return c; }
export func reply(Response r): Response { return r; }
export class Api { Response last; func Api(Response r) { this.last = r; } func give(): Response { return this.last; } }
`
	const src = `import donor;
from http import Response as R;
donor.Client c = donor.use(donor.Client());
R r = donor.reply(R("x", 200));
R s = donor.Api(r).give();
R l = donor.Api(r).last;
`
	if got := spellingErrors(t, donor, src); len(got) != 0 {
		t.Fatalf("unexpected errors: %q", got)
	}
}
