package transpiler_test

import "testing"

func TestEnumMethodDecoratorsDiagnose(t *testing.T) {
	for _, src := range []string{
		"import io;\nfunc keep(any f): any { return f; }\nenum Size { Small, Large; @keep func add(int x): int { return x; } }\nexport func main() { io.println(Size.Small.add(1)); }",
		"import io;\nenum Size { Small, Large(int); @Meta(\"m\") func add(int x): int { return x; } }\nexport func main() { io.println(Size.Small.add(1)); }",
	} {
		diags, _ := transpileForDiagnostics(t, src)
		if !errorWith(diags, "decorators on enum method Size.add are not supported by --native yet") {
			t.Fatalf("want enum method decorator diagnostic for\n%s\ngot %v", src, diags)
		}
	}
}
