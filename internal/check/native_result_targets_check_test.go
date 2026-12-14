package check

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"geblang/internal/modules"
)

const nativeResultDonor = `module native_result_donor;

export func takesInt(int n): int { return n; }
export func label(): string { return "s"; }

export class Base {
    func take(int n): int { return n; }
    func label(): string { return "s"; }
}
`

const nativeResultPrelude = `import io;
import json;
import re;
import native_result_donor as donor;
from json import stringify;
func takesInt(int n): int { return n; }
class Taker {
    int slot = 0;
    func take(int n): int { return n; }
    func label(): string { return "s"; }
}
class SubTaker extends Taker {}
class Built { func Built(int n) {} }
class Derived extends donor.Base {}
`

func nativeResultDiagnostics(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "native_result_donor.gb"), []byte(nativeResultDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}
	_, diags := Source(filepath.Join(dir, "main.gb"), nativeResultPrelude+body, opts)
	var got []string
	for _, d := range diags {
		got = append(got, d.String()[strings.Index(d.String(), "main.gb:")+len("main.gb:"):])
	}
	return got
}

func TestCheck_NativeAndCallResults_ReportedInEveryTypedContext(t *testing.T) {
	cases := []struct {
		body string
		want string
	}{
		{"int v = json.stringify(1);", "15:14: error[semantic]: cannot assign string to int v"},
		{"int v = stringify(1);", "15:9: error[semantic]: cannot assign string to int v"},
		{"func r(): int { return json.stringify(1); }", "15:29: error[semantic]: cannot return string from r returning int"},
		{"int v = 0;\nv = json.stringify(1);", "16:10: error[semantic]: cannot assign string to int v"},
		{"Taker t = Taker();\nt.slot = json.stringify(1);", "16:3: error[semantic]: cannot assign string to int field Taker.slot"},
		{"int v = io.println(\"x\");", "15:12: error[semantic]: cannot assign null to int v"},
		{"string v = re.compile(\"a\");", "15:15: error[semantic]: cannot assign re.Pattern to string v"},
		{"re.Pattern p = re.compile(\"a\");\nint v = p.findAll(\"a\");", "16:11: error[semantic]: cannot assign list<string> to int v"},
		{"takesInt(json.stringify(1));", "15:10: error[semantic]: takesInt expects int for parameter 'n', got string"},
		{"takesInt(stringify(1));", "15:10: error[semantic]: takesInt expects int for parameter 'n', got string"},
		{"Taker t = Taker();\nt.take(json.stringify(1));", "16:3: error[semantic]: Taker.take expects int for parameter 'n', got string"},
		{"SubTaker t = SubTaker();\nt.take(json.stringify(1));", "16:3: error[semantic]: SubTaker.take expects int for parameter 'n', got string"},
		{"Built b = Built(json.stringify(1));", "15:17: error[semantic]: Built expects int for parameter 'n', got string"},
		{"donor.takesInt(json.stringify(1));", "15:7: error[semantic]: donor.takesInt expects int for parameter 'n', got string"},
		{"Derived d = Derived();\nd.take(json.stringify(1));", "16:3: error[semantic]: Derived.take expects int for parameter 'n', got string"},
		{"takesInt(donor.label());", "15:10: error[semantic]: takesInt expects int for parameter 'n', got string"},
		{"Taker t = Taker();\ntakesInt(t.label());", "16:10: error[semantic]: takesInt expects int for parameter 'n', got string"},
		{"SubTaker t = SubTaker();\ntakesInt(t.label());", "16:10: error[semantic]: takesInt expects int for parameter 'n', got string"},
		{"Derived d = Derived();\ntakesInt(d.label());", "16:10: error[semantic]: takesInt expects int for parameter 'n', got string"},
		{"takesInt(\"x\".upper());", "15:10: error[semantic]: takesInt expects int for parameter 'n', got string"},
		{"Built b = Built(donor.label());", "15:17: error[semantic]: Built expects int for parameter 'n', got string"},
	}
	for _, tc := range cases {
		// Act
		got := nativeResultDiagnostics(t, tc.body)

		// Assert
		if !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%q:\ngot  %q\nwant %q", tc.body, got, tc.want)
		}
	}
}

func TestCheck_NullableAnyAndUntypedLetResults_StayUnreported(t *testing.T) {
	bodies := []string{
		"?string v = re.find(\"a\", \"abc\");",
		"string v = re.find(\"a\", \"abc\");",
		"func takesStr(string s): int { return 0; }\ntakesStr(re.find(\"a\", \"abc\"));",
		"?int v = io.println(\"x\");",
		"any v = io.println(\"x\");",
		"int v = json.parse(\"1\");",
		"takesInt(json.parse(\"1\"));",
		"let d = json.stringify(1);\nint e = d;",
		"re.Pattern p = re.compile(\"a\");\nlist<string> v = p.findAll(\"a\");",
		"dict<string, any> v = json.parse(\"{}\");",
	}
	for _, body := range bodies {
		// Act
		got := nativeResultDiagnostics(t, body)

		// Assert
		if len(got) > 0 {
			t.Errorf("%q: want no diagnostics, got %q", body, got)
		}
	}
}

func TestCheck_AmbiguousNativeOverloadResult_StaysUnreported(t *testing.T) {
	// Arrange
	body := "let h = io.open(\"/tmp/x\", \"w\");\nstring v = io.writeBytes(h, \"x\" as bytes);"

	// Act
	got := nativeResultDiagnostics(t, body)

	// Assert
	if len(got) > 0 {
		t.Errorf("want no diagnostics for an arity-ambiguous result, got %q", got)
	}
}

func TestCheck_ImplementerThroughReexportedInterface_PassesAsArgument(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	files := map[string]string{
		"contract_ifc.gb":    "module contract_ifc;\nexport interface Store { func get(): int; }\n",
		"contract_facade.gb": "module contract_facade;\nimport contract_ifc;\nexport type Store = contract_ifc.Store;\n",
		"contract_impl.gb":   "module contract_impl;\nimport contract_facade;\nexport class Impl implements contract_facade.Store { func get(): int { return 1; } }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	source := "import contract_ifc;\nimport contract_impl as impl;\nfunc use(contract_ifc.Store s): int { return s.get(); }\nuse(impl.Impl());\n"

	// Act
	_, diags := Source(filepath.Join(dir, "main.gb"), source, Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true})

	// Assert
	if len(diags) > 0 {
		t.Errorf("want no diagnostics, got %v", diags)
	}
}
