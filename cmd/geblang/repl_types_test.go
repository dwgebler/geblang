package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func replInModuleDir(t *testing.T, lines string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"depot.gb":      "module depot;\nexport class Item { func plain(): int { return 1; } }\nexport interface Mail { func hi(): string; }\nexport type Post = Mail;\nexport func send(Mail m): string { return m.hi(); }\n",
		"deep/depot.gb": "module deep.depot;\nexport class Item { func deep(): int { return 7; } }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	if code := runREPL(strings.NewReader(lines+":quit\n"), &out, &errOut, replConfig{}); code != 0 {
		t.Fatalf("repl exit code %d (stderr %q)", code, errOut.String())
	}
	return out.String(), errOut.String()
}

func TestREPLTypesOfEarlierImports(t *testing.T) {
	out, errOut := replInModuleDir(t, `import depot;
class W implements depot.Post { func hi(): string { return "hi w"; } }
class X extends depot.Item {}
interface Y extends depot.Mail {}
depot.Mail m = W();
depot.Item x = X();
depot.send(m)
from depot import Mail, Item as Thing;
class V implements Mail { func hi(): string { return "hi v"; } }
depot.Mail v = V();
Mail v2 = v;
Thing t = X();
depot.send(v2)
`)
	if errOut != "" {
		t.Fatalf("unexpected errors:\n%s", errOut)
	}
	if !strings.Contains(out, "hi w") || !strings.Contains(out, "hi v") {
		t.Fatalf("calls did not run:\n%s", out)
	}
}

func TestREPLTypesFollowTheLatestDeclaration(t *testing.T) {
	out, errOut := replInModuleDir(t, `import depot as other;
import deep.depot as depot;
type Num = int;
Num a = 1;
type Num = string;
Num b = "text b";
b
class K extends depot.Item {}
class K {}
depot.Item k = K();
k.deep()
class Bad extends ValueError { func Bad(string m) { parent(m); } }
ValueError e = Bad("x");
`)
	if strings.Count(errOut, "\n") != 2 || !strings.Contains(errOut, `"K" is already declared`) {
		t.Fatalf("want only the redeclared class refused:\n%s", errOut)
	}
	if !strings.Contains(out, "text b") || !strings.Contains(out, "7") {
		t.Fatalf("lines did not run:\n%s", out)
	}
}

func TestREPLStillRefusesWrongTypes(t *testing.T) {
	_, errOut := replInModuleDir(t, `import depot;
class W implements depot.Mail { func hi(): string { return "hi"; } }
depot.Item i = W();
W w = 5;
import missing.thing;
missing.thing.T t = 1;
`)
	for _, want := range []string{"cannot assign W to depot.Item i", "cannot assign int to W w"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("missing %q in:\n%s", want, errOut)
		}
	}
}
