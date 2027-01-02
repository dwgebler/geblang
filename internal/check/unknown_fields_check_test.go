package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fieldDonor = `module fielddonor;
export class Base {
    int known = 1;
    func items(): list<int> { return [1]; }
}
export class Open {
    func __get(string name): any { return name; }
}
export class Mixed extends Base {
    int extra = 2;
    func items(): list<int> { return [2]; }
}
`

func fieldDiagnostics(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fielddonor.gb"), []byte(fieldDonor), 0o644); err != nil {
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

const fieldClasses = "import io;\nclass A {\n    int known = 1;\n    func items(): list<int> { return [1]; }\n}\n"

func TestCheckReportsUnknownFields(t *testing.T) {
	cases := map[string][2]string{
		"constructed":         {fieldClasses + "let a = A();\nio.println(a.wrong);\n", "error[semantic]: A has no field wrong"},
		"typed constructed":   {fieldClasses + "A a = A();\nio.println(a.wrong);\n", "error[semantic]: A has no field wrong"},
		"other case":          {fieldClasses + "let a = A();\nio.println(a.Known);\n", "error[semantic]: A has no field Known"},
		"this":                {"class A {\n    func f(): any { return this.wrong; }\n}\n", "warning[semantic]: A has no field wrong; declare it in the class if only subclasses define it"},
		"method on this":      {"class A {\n    list<int> xs = [];\n    func f(): int { return this.wrong.length(); }\n}\n", "warning[semantic]: A has no field wrong; declare it in the class if only subclasses define it"},
		"write to this":       {"class A {\n    func f(): void { this.wrong = 1; }\n}\n", "warning[semantic]: A has no field wrong; declare it in the class if only subclasses define it"},
		"parameter":           {fieldClasses + "func f(A a): any {\n    return a.wrong;\n}\nio.println(f(A()));\n", "warning[semantic]: A has no field wrong"},
		"imported":            {"import io;\nfrom fielddonor import Base;\nlet b = Base();\nio.println(b.wrong);\n", "error[semantic]: Base has no field wrong"},
		"qualified":           {"import io;\nimport fielddonor;\nlet b = fielddonor.Base();\nio.println(b.wrong);\n", "error[semantic]: fielddonor.Base has no field wrong"},
		"inherited class":     {"import io;\nfrom fielddonor import Base;\nclass B extends Base { }\nlet b = B();\nio.println(b.wrong);\n", "error[semantic]: B has no field wrong"},
		"enum value":          {"import io;\nenum E { One }\nlet e = E.One;\nio.println(e.wrong);\n", "error[semantic]: E has no field wrong"},
		"built-in value":      {"import io;\nlet xs = [1];\nio.println(xs.wrong);\n", "error[semantic]: list has no field wrong"},
		"result of this call": {"class A {\n    func two(): list<int> { return [1]; }\n    func t(): any { return this.two().total(); }\n}\n", "error[semantic]: list has no method total"},
		"let of this call":    {"class A {\n    func two(): list<int> { return [1]; }\n    func t(): any {\n        let xs = this.two();\n        return xs.total();\n    }\n}\n", "error[semantic]: list has no method total"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := fieldDiagnostics(t, c[0])

			if len(diags) != 1 || !strings.HasSuffix(diags[0], c[1]) {
				t.Fatalf("diagnostics %v, want only %q", diags, c[1])
			}
		})
	}
}

func TestCheckAcceptsFieldsThatMayExist(t *testing.T) {
	cases := map[string]string{
		"declared and inherited": "import io;\nfrom fielddonor import Base;\nclass B extends Base {\n    func f(): int { return this.known; }\n}\nlet b = B();\nio.println(b.known);\nio.println(b.f());\n",
		"method value":           fieldClasses + "let a = A();\nlet f = a.items;\nio.println(f());\n",
		"get hook":               "import io;\nfrom fielddonor import Open;\nlet o = Open();\nio.println(o.anything);\n",
		"inherited get hook":     "import io;\nfrom fielddonor import Open;\nclass P extends Open {\n    func f(): any { return this.anything; }\n}\nlet p = P();\nio.println(p.anything);\nio.println(p.f());\n",
		"set hook":               "class A {\n    func __set(string n, any v): void { }\n    func f(): void { this.anything = 1; }\n}\n",
		"subclass has it":        "class A { }\nclass B extends A {\n    int extra = 1;\n}\nfunc f(A a): any {\n    return a.extra;\n}\n",
		"imported subclass":      "from fielddonor import Base;\nfunc f(Base b): any {\n    return b.extra;\n}\n",
		"any value":              "func f(any a): any {\n    return a.whatever;\n}\n",
		"length":                 "import io;\nlet xs = [1];\nio.println(xs.length);\n",
		"override changes type":  "class A {\n    func v(): any { return [1]; }\n    func f(): any { return this.v().total(); }\n}\n",
		"optional read":          fieldClasses + "func f(?A a): any {\n    return a?.known;\n}\nio.println(f(null));\n",
		"error members":          "import io;\ntry {\n    throw ValueError(\"x\");\n} catch (Error e) {\n    io.println(e.message);\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if diags := fieldDiagnostics(t, src); len(diags) != 0 {
				t.Fatalf("diagnostics %v, want none", diags)
			}
		})
	}
}

func TestUnknownFieldsAreNotReportedWhenRunning(t *testing.T) {
	src := fieldClasses + "let a = A();\nio.println(a.wrong);\n"
	dir := t.TempDir()

	// A run analyses without lint.
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))

	if len(diags) != 0 {
		t.Fatalf("a run would stop on %v", diags)
	}
}

func TestCheckWithoutLintKeepsErrorsOnly(t *testing.T) {
	src := "import db;\nclass A {\n    func f(): any { return this.gone; }\n    func g(): any { return this.nope(); }\n}\n" +
		"let a = A();\na.wrong;\n[1].map((x) => x).size();\ndb.Connection.close();\n"
	dir := t.TempDir()
	opts := classCheckOpts(dir)
	opts.RunErrors = true

	_, diags := Source(filepath.Join(dir, "main.gb"), src, opts)

	got := []string{}
	for _, d := range diags {
		got = append(got, string(d.Severity)+": "+d.Message)
	}
	want := "error: A has no field wrong|error: list has no method size|error: db.Connection has no method close"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %v, want %q", got, want)
	}
}
