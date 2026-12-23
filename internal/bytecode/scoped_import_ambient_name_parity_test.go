package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const ambientDonor = `module dn;
export class Client { func who(): string { return "dn"; } }
export class Request { func who(): string { return "dnr"; } }
export class Pattern { func who(): string { return "dnp"; } }
export class SubClient extends Client { }
export interface LogInterface { func only(): int; }
export class Lg implements LogInterface { func only(): int { return 4; } }
`

func TestScopedImportType_UserTypeNamedLikeANativeType(t *testing.T) {
	for name, tc := range map[string]struct{ source, want string }{
		"instanceof":       {"func f(any v): bool { from dn import Client; return v instanceof Client; }\nio.println(f(dn.Client()));\nio.println(f(dn.SubClient()));\nio.println(f(http.newClient({})));\n", "true\ntrue\nfalse\n"},
		"cast and call":    {"func f(any v): string { from dn import Client; Client c = v as Client; return c.who(); }\nio.println(f(dn.Client()));\n", "dn\n"},
		"annotations":      {"func f(): string { from dn import Request; Request r = Request(); list<Request> l = [r]; ?Request q = l[0]; func g(Request x): Request { return x; } return g(q ?? r).who(); }\nio.println(f());\n", "dnr\n"},
		"arrow parameter":  {"func f(): string { from dn import Request; let g = (Request r) => r.who(); return g(Request()); }\nio.println(f());\n", "dnr\n"},
		"interface":        {"func f(): int { from dn import LogInterface; LogInterface l = dn.Lg(); return l.only(); }\nio.println(f());\n", "4\n"},
		"native outside":   {"func f(any v): bool { from dn import Client; return v instanceof Client; }\nfunc g(any v): bool { return v instanceof Client; }\nio.println(\"${f(dn.Client())} ${g(dn.Client())} ${f(http.newClient({}))} ${g(http.newClient({}))}\");\n", "true false false true\n"},
		"two owners":       {"func f(any v): bool { from dn import Pattern; return v instanceof Pattern; }\nfunc g(any v): bool { return v instanceof Pattern; }\nio.println(\"${f(dn.Pattern())} ${f(re.compile(\"a\"))} ${g(re.compile(\"a\"))}\");\n", "true false true\n"},
		"no body import":   {"any c = dn.Client();\nany h = http.newClient({});\nfunc kind(any v): string { return match (v) { case Client x => \"native\"; default => \"other\"; }; }\nio.println(\"${c instanceof Client} ${h instanceof Client} ${c instanceof ?Client} ${[c] instanceof list<Client>} ${kind(c)} ${kind(h)}\");\n", "false true false false other native\n"},
		"native classes":   {"class Mine extends http.Response { }\nany r = http.response(\"x\");\nio.println(\"${r instanceof Response} ${r instanceof Request} ${Mine() instanceof Response} ${http.Request() instanceof Request}\");\n", "true false true true\n"},
		"native interface": {"import log;\nclass L implements log.LogInterface { func handle(any a, any b, any c): void {} }\nio.println(\"${L() instanceof LogInterface} ${dn.Lg() instanceof LogInterface}\");\n", "true false\n"},
		"native in body":   {"func f(any v): bool { from http import Client; Client c = v as Client; return c instanceof Client; }\nfunc g(any v): bool { return v instanceof Client; }\nio.println(\"${f(http.newClient({}))} ${g(http.newClient({}))}\");\n", "true true\n"},
		"renamed import":   {"func f(any v): bool { from dn import Client as Request; return v instanceof Request; }\nio.println(\"${f(dn.Client())} ${f(dn.Request())}\");\n", "true false\n"},
		"before import":    {"func f(any v): string { bool a = v instanceof Client; from dn import Client; return \"${a} ${v instanceof Client}\"; }\nio.println(f(http.newClient({})));\n", "true false\n"},
		"method and block": {"class M { func go(any v): bool { if (true) { from dn import Client; return v instanceof Client; } return false; } }\nclass S extends M { }\nio.println(S().go(dn.Client()));\n", "true\n"},
		"wrong value":      {"func f(any v): void { from dn import Client; try { Client c = v; io.println(c.who()); } catch (TypeError e) { io.println(\"rejected\"); } }\nf(dn.Client());\nf(http.newClient({}));\n", "dn\nrejected\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "dn.gb"), []byte(ambientDonor), 0o644); err != nil {
				t.Fatal(err)
			}

			evaluated, compiled := parityOutputsModulesDir(t, dir, "import io;\nimport http;\nimport re;\nimport dn;\n"+tc.source)

			if evaluated != tc.want || compiled != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", evaluated, compiled, tc.want)
			}
		})
	}
}
