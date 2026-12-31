package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkedDiagnostics(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	shapes := "module shapes;\nexport class Connection {\n    static func make(): Connection { return Connection(); }\n    func nowhere(): int { return 1; }\n}\nexport let sqrt = Connection();\n"
	if err := os.WriteFile(filepath.Join(dir, "shapes.gb"), []byte(shapes), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := classCheckOpts(dir)
	opts.Lint = true
	_, diags := Source(filepath.Join(dir, "main.gb"), src, opts)
	out := []string{}
	for _, d := range diags {
		out = append(out, d.String())
	}
	return out
}

func TestCheckRejectsMethodsOnNativeTypeAndFunctionNames(t *testing.T) {
	cases := map[string][2]string{
		"value type":    {"import datetime;\ndatetime.Instant.nowhere();\n", "datetime.Instant has no method nowhere"},
		"value in let":  {"import datetime;\nlet a = datetime.Instant.now();\n", "datetime.Instant has no method now"},
		"class":         {"import db;\ndb.Connection.nowhere();\n", "db.Connection has no method nowhere"},
		"class method":  {"import db;\ndb.Connection.close();\n", "db.Connection has no method close"},
		"function":      {"import math;\nlet a = math.sqrt.nowhere();\n", "math.sqrt has no method nowhere"},
		"import alias":  {"import datetime as d;\nd.Instant.nowhere();\n", "d.Instant has no method nowhere"},
		"from import":   {"from datetime import Instant;\nInstant.nowhere();\n", "Instant has no method nowhere"},
		"renamed":       {"from datetime import Instant as Moment;\nMoment.nowhere();\n", "Moment has no method nowhere"},
		"in a function": {"import datetime;\nfunc f(): any {\n    return datetime.Instant.nowhere();\n}\n", "datetime.Instant has no method nowhere"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := checkedDiagnostics(t, c[0])

			if len(diags) != 1 || !strings.Contains(diags[0], "error[semantic]: "+c[1]) {
				t.Fatalf("diagnostics %v, want one error containing %q", diags, c[1])
			}
		})
	}
}

func TestCheckRejectsUnknownMethodsOnNativeObjects(t *testing.T) {
	cases := map[string][2]string{
		"connection":  {"import db;\nlet c = db.Connection(\"sqlite\", \":memory:\");\nc.nowhere();\n", "db.Connection has no method nowhere"},
		"transaction": {"import db;\nfunc f(db.Transaction tx): void {\n    tx.nowhere();\n}\n", "db.Transaction has no method nowhere"},
		"rows":        {"import db;\nfunc f(db.Rows rows): void {\n    rows.nowhere();\n}\n", "db.Rows has no method nowhere"},
		"statement":   {"import db;\nfunc f(db.Statement s): void {\n    s.nowhere();\n}\n", "db.Statement has no method nowhere"},
		"request":     {"import http;\nfunc f(http.Request r): void {\n    r.nowhere();\n}\n", "http.Request has no method nowhere"},
		"response":    {"import http;\nfunc f(http.Response r): void {\n    r.nowhere();\n}\n", "http.Response has no method nowhere"},
		"ip set":      {"import net;\nfunc f(net.IpSet s): void {\n    s.nowhere();\n}\n", "net.IpSet has no method nowhere"},
		"from type":   {"from db import Connection;\nfunc f(Connection c): void {\n    c.nowhere();\n}\n", "db.Connection has no method nowhere"},
		"pattern":     {"import re;\nre.compile(\"a\").nowhere();\n", "re.Pattern has no method nowhere"},
		"from import": {"from db import Connection;\nlet c = Connection(\"sqlite\", \":memory:\");\nc.nowhere();\n", "Connection has no method nowhere"},
		"chained":     {"import http;\nhttp.get(\"http://x/\").nowhere();\n", "http.Response has no method nowhere"},
		"body import": {"func f(): void {\n    from db import Connection;\n    Connection.nowhere();\n}\n", "Connection has no method nowhere"},
		"protocol":    {"import process;\nfunc f(process.Result r): any {\n    return r.__zork();\n}\n", "process.Result has no method __zork"},
		"pcre":        {"import pcre;\npcre.compile(\"a\").nowhere();\n", "pcre.Pattern has no method nowhere"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := checkedDiagnostics(t, c[0])

			if len(diags) != 1 || !strings.Contains(diags[0], "error[semantic]: "+c[1]) {
				t.Fatalf("diagnostics %v, want one containing %q", diags, c[1])
			}
		})
	}
}

func TestCheckWarnsOfUnknownMethodsOnThis(t *testing.T) {
	cases := map[string][2]string{
		"plain class": {"class Box {\n    func go(): void { this.nowhere(); }\n}\n", "Box has no method nowhere"},
		"subclass":    {"class Base {\n    func a(): void {}\n}\nclass Sub extends Base {\n    func go(): void { this.a(); this.nowhere(); }\n}\n", "Sub has no method nowhere"},
		"test class":  {"import test;\nclass MyTest extends test.Test {\n    @test\n    func one(): void { this.assertEqauls(1, 1); }\n}\n", "MyTest has no method assertEqauls"},
		"closure":     {"class Box {\n    func go(): callable { return func(): void { this.nowhere(); }; }\n}\n", "Box has no method nowhere"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := checkedDiagnostics(t, c[0])

			if len(diags) != 1 || !strings.Contains(diags[0], "warning[semantic]: "+c[1]) {
				t.Fatalf("diagnostics %v, want one warning containing %q", diags, c[1])
			}
		})
	}
}

func TestCheckAcceptsMethodsThatMayExist(t *testing.T) {
	cases := map[string]string{
		"invoke":                "import math;\nlet a = math.sqrt.__invoke(4);\n",
		"static of a class":     "class Box {\n    static func make(): Box { return Box(); }\n}\nlet b = Box.make();\n",
		"shadowed module":       "class Holder {\n    func Instant(): Holder { return this; }\n    func nowhere(): void {}\n}\nfunc f(Holder datetime): void {\n    datetime.Instant().nowhere();\n}\n",
		"module function":       "import datetime;\nlet s = datetime.nowInstant().unix();\n",
		"source module":         "import store;\nlet s = store.Store();\ns.set(\"a\", 1);\n",
		"protocol method":       "import db;\nfunc f(db.Rows rows): void {\n    rows.__iter();\n}\n",
		"abstract":              "@abstract\nclass Base {\n    @abstract\n    func step(): void {}\n    func go(): void { this.step(); }\n}\n",
		"call dunder":           "class Any {\n    func __call(string name, list<any> args): any { return name; }\n    func go(): any { return this.whatever(); }\n}\n",
		"known methods":         "import db;\nimport http;\nimport re;\nlet c = db.Connection(\"sqlite\", \":memory:\");\nc.exec(\"select 1\");\nlet tx = c.begin();\ntx.rollback();\nint s = http.get(\"http://x/\").status();\nbool m = re.compile(\"a\").test(\"a\");\n",
		"subclass":              "import db;\nclass Mine extends db.Connection {\n    func Mine() { parent(\"sqlite\", \":memory:\"); }\n    func extra(): int { return 1; }\n    func more(): int { return this.extra(); }\n}\nint n = Mine().extra();\n",
		"own class name":        "class Connection {\n    func nowhere(): void {}\n}\nConnection().nowhere();\n",
		"reassigned":            "import db;\nany c = db.Connection(\"sqlite\", \":memory:\");\nc = \"text\";\nc.upper();\n",
		"body import, static":   "from db import Connection;\nfunc f(Connection c): any {\n    c.close();\n    from shapes import Connection;\n    return Connection.make();\n}\n",
		"body import, typed":    "from db import Connection;\nfunc g(Connection c): void { c.close(); }\nfunc f(): int {\n    from shapes import Connection;\n    Connection c = Connection();\n    return c.nowhere();\n}\n",
		"body import, let":      "from db import Connection;\nfunc g(Connection c): void { c.close(); }\nfunc f(): int {\n    from shapes import Connection;\n    let c = Connection();\n    return c.nowhere();\n}\n",
		"body import, function": "from math import sqrt;\nlet two = sqrt(4);\nfunc f(): int {\n    from shapes import sqrt;\n    return sqrt.nowhere();\n}\n",
		"body import, module":   "import db;\nfunc g(db.Connection c): void { c.close(); }\nfunc f(): any {\n    import shapes as db;\n    return db.Connection.make();\n}\n",
		"cast to any":           "class Box {\n    func go(): any { return (this as any).nowhere(); }\n}\n",
		"interface default":     "interface Named {\n    func name(): string;\n    func hello(): string { return \"hi \" + this.name(); }\n}\n",
		"interface method":      "interface Named {\n    func name(): string;\n}\n@abstract\nclass Base implements Named {\n    @abstract\n    func name(): string { return \"\"; }\n    func hello(): string { return this.name(); }\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diags := checkedDiagnostics(t, src)

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}
