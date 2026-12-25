package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReexportedType_FacadeIsTheOnlyImport_AcceptsImplementers(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"mailsource.gb": "module mailsource;\nexport interface Mail { func subject(): string; }\nexport class Base { func hi(): string { return \"hi\"; } }\nexport func send(Mail m): string { return m.subject(); }\n",
		"mailfacade.gb": "module mailfacade;\nimport mailsource as inner;\nexport type Mail = inner.Mail;\nexport type Base = inner.Base;\nexport func send(inner.Mail m): string { return inner.send(m); }\nexport func greet(inner.Base b): string { return b.hi(); }\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	program := `import io;
import mailfacade;
class A implements mailfacade.Mail { func subject(): string { return "a"; } }
class B extends mailfacade.Base {}
mailfacade.Mail m = A();
mailfacade.Base b = B();
io.println(mailfacade.send(m) + mailfacade.send(A()) + mailfacade.greet(b) + mailfacade.greet(B()));
`

	ev, vm := parityOutputsModulesDir(t, dir, program)

	if ev != "aahihi\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
}
