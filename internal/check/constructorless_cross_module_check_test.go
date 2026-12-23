package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCheckModules(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func constructorlessModules() map[string]string {
	return map[string]string{
		"rootmod.gb": "module rootmod;\nexport class Root {\n    int n = 0;\n    func Root(int n) {\n        this.n = n;\n    }\n}\nexport class Fault extends Error {}\n",
		"midmod.gb":  "module midmod;\nimport rootmod;\nexport class Mid extends rootmod.Root {}\nexport class MidFault extends rootmod.Fault {}\nexport class Odd extends Unknown {}\n",
	}
}

func TestCheck_ConstructorlessSubclassAcrossModules_FlagsArguments(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	writeCheckModules(t, dir, constructorlessModules())
	file := filepath.Join(dir, "main.gb")
	src := `import midmod;
from midmod import Mid;
class Local extends midmod.Mid {}
class Deeper extends Local {}
let a = Local(1);
let b = Deeper(2);
let c = midmod.Mid(3);
let d = Mid(4);
`

	// Act
	_, diags := Source(file, src, classCheckOpts(dir))

	// Assert
	want := []string{
		"Local constructor expects no arguments",
		"Deeper constructor expects no arguments",
		"no matching overload for midmod.Mid: got (int)",
		"no matching overload for Mid: got (int)",
	}
	for _, w := range want {
		if !hasDiag(diags, "semantic", w) {
			t.Errorf("missing %q in %+v", w, diags)
		}
	}
}

func TestCheck_ConstructorlessSubclassAcrossModules_AllowsZeroArgsAndErrorMessages(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	writeCheckModules(t, dir, constructorlessModules())
	file := filepath.Join(dir, "main.gb")
	src := `import midmod;
class Local extends midmod.Mid {}
class LocalFault extends midmod.MidFault {}
class LocalOdd extends midmod.Odd {}
let a = Local();
let b = midmod.Mid();
let f = LocalFault("boom");
let g = midmod.MidFault("boom");
let o = LocalOdd(1);
`

	// Act
	_, diags := Source(file, src, classCheckOpts(dir))

	// Assert
	for _, d := range diags {
		if d.Severity == SeverityError && (strings.Contains(d.Message, "constructor") || strings.Contains(d.Message, "no matching overload")) {
			t.Errorf("unexpected diagnostic: %s", d.Message)
		}
	}
}
