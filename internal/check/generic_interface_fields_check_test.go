package check

import (
	"os"
	"path/filepath"
	"testing"
)

const genericInterfaceFieldModule = "module gifdonor;\nexport class Zed {}\nexport type Name = string;\nexport interface Keyed<T> {\n    T key;\n}\nexport interface Listed<A> extends Keyed<list<A>> {}\nexport interface ZedKeyed extends Keyed<Zed> {}\nexport type TextKeyed = Keyed<Name>;\n"

const genericInterfaceFieldPrelude = "import gifdonor as d;\ntype Num = int;\ninterface Keyed<T> {\n    T key;\n}\ninterface Pair<K, V> {\n    K first;\n    V second;\n}\ninterface Text {\n    string key;\n}\ninterface Number {\n    int key;\n}\n"

func genericInterfaceFieldDiagnostics(t *testing.T, source string) []Diagnostic {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gifdonor.gb"), []byte(genericInterfaceFieldModule), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), genericInterfaceFieldPrelude+source, classCheckOpts(dir))
	return diags
}

func TestGenericInterfaceFieldWritesUseTheTypeArgument(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"class X implements Keyed<string> {\n    func X() {\n        this.key = 5;\n    }\n}\n", "cannot assign int to string field X.key"},
		{"class X implements Keyed<string> {}\nlet x = X();\nx.key = 5;\n", "cannot assign int to string field X.key"},
		{"class X implements Keyed<string> {}\nclass S extends X {}\nlet x = S();\nx.key = 5;\n", "cannot assign int to string field S.key"},
		{"class X<V> implements Keyed<V> {}\nlet x = X<string>();\nx.key = 5;\n", "cannot assign int to string field X.key"},
		{"class X<K, V> implements Pair<V, K> {}\nlet x = X<int, string>();\nx.first = 5;\n", "cannot assign int to string field X.first"},
		{"class X implements d.Keyed<string> {}\nlet x = X();\nx.key = 5;\n", "cannot assign int to string field X.key"},
		{"class X implements d.TextKeyed {}\nlet x = X();\nx.key = 5;\n", "cannot assign int to string field X.key"},
		{"class X implements d.Listed<int> {}\nlet x = X();\nx.key = 5;\n", "cannot assign int to list<int> field X.key"},
	} {
		// Act
		diags := genericInterfaceFieldDiagnostics(t, tc.source)

		// Assert
		if !diagnosticsMention(diags, tc.want) {
			t.Fatalf("source %q: expected %q, got %v", tc.source, tc.want, diags)
		}
	}
}

func TestGenericInterfaceFieldsAcceptTheTypeArgument(t *testing.T) {
	// Arrange
	source := `class Zed {}
class X implements Keyed<string>, Text, d.TextKeyed {}
class N implements Keyed<Num>, Number {}
class V<A> implements Keyed<A>, d.Keyed<A> {}
class Z implements d.Keyed<d.Zed>, d.ZedKeyed {}
class Mine implements d.Keyed<Zed> {}
let x = X();
x.key = "a";
string s = x.key;
let n = N();
n.key = 1;
let v = V<string>();
v.key = "a";
let z = Z();
z.key = d.Zed();
let m = Mine();
m.key = Zed();
`

	// Act
	diags := genericInterfaceFieldDiagnostics(t, source)

	// Assert
	if hasError(diags) {
		t.Fatalf("unexpected errors: %v", diags)
	}
}

func TestGenericInterfaceFieldConflictsCompareBoundTypes(t *testing.T) {
	for _, tc := range []struct{ clause, want string }{
		{"Keyed<int>, Text", "class C inherits field key from Keyed (int) and Text (string) with conflicting types"},
		{"Keyed<Num>, Keyed<string>", "class C inherits field key from Keyed (Num) and Keyed (string) with conflicting types"},
		{"Text, d.Keyed<int>", "class C inherits field key from Text (string) and Keyed (int) with conflicting types"},
		{"Number, d.TextKeyed", "class C inherits field key from Number (int) and Keyed (Name) with conflicting types"},
	} {
		// Act
		diags := genericInterfaceFieldDiagnostics(t, "class C implements "+tc.clause+" {}\n")

		// Assert
		if !diagnosticsMention(diags, tc.want) {
			t.Fatalf("clause %q: expected %q, got %v", tc.clause, tc.want, diags)
		}
	}
}
