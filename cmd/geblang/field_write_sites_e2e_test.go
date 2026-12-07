package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fieldWriteSitesDonor = `module accounts;

export class Account {
    string owner;
    int balance;
    func Account(string owner, int balance) {
        this.owner = owner;
        this.balance = balance;
    }
}

export class Base {
    int x;
    func Base(int v) { this.x = v; }
}
`

const fieldWriteSitesClasses = `class Savings extends d.Account {
    float rate;
    func Savings(string owner, float rate) {
        parent(owner, 100);
        this.rate = rate;
    }
}

class Shadow extends d.Base {
    string x;
    func Shadow() { parent(5); }
}

@immutable
class Frozen {
    int v;
    func Frozen(int v) { this.v = v; }
}

func attempt(callable body): string {
    try {
        body();
        return "ok";
    } catch (Error e) {
        return "${e.class}: ${e.message}";
    }
}
`

const fieldWriteSitesRun = `    for (int i = 0; i < 2; i++) {
        let sv = Savings("ann", 0.5f);
        io.println("${sv.owner} ${sv.balance} ${sv.rate}");
        io.println(d.Base(i).x);
        io.println(attempt(() => Shadow()));
        let f = Frozen(i);
        io.println(attempt(() => { f.v = 9; }));
    }
`

const fieldWriteSitesWant = `ann 100 0.5
0
TypeError: cannot assign int to string field Shadow.x
ImmutableError: cannot modify frozen instance of Frozen
ann 100 0.5
1
TypeError: cannot assign int to string field Shadow.x
ImmutableError: cannot modify frozen instance of Frozen`

func writeFieldWriteSitesFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestFieldWriteSitesScriptRuns covers a cold VM run, a .gbc-cached run and the evaluator.
func TestFieldWriteSitesScriptRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFieldWriteSitesFile(t, dir, "accounts.gb", fieldWriteSitesDonor)
	writeFieldWriteSitesFile(t, dir, "main.gb", "import io;\nimport accounts as d;\n\n"+fieldWriteSitesClasses+"\nfunc main(): void {\n"+fieldWriteSitesRun+"}\nmain();\n")
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != fieldWriteSitesWant {
			t.Fatalf("%v output = %q, want %q", args, got, fieldWriteSitesWant)
		}
	}
}

// TestFieldWriteSitesBuiltBinary covers a geblang build binary.
func TestFieldWriteSitesBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFieldWriteSitesFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeFieldWriteSitesFile(t, dir, "accounts.gb", fieldWriteSitesDonor)
	writeFieldWriteSitesFile(t, dir, "app.gb", "module app;\nimport io;\nimport accounts as d;\n\n"+fieldWriteSitesClasses+"\nexport func main(): int {\n"+fieldWriteSitesRun+"    return 0;\n}\n")
	out := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, ".")
	build.Dir = dir
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build failed: %v\n%s", err, combined)
	}
	run := exec.Command(out)
	run.Dir = t.TempDir()
	combined, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("run built binary: %v\n%s", err, combined)
	}
	if got := strings.TrimSpace(string(combined)); got != fieldWriteSitesWant {
		t.Errorf("built binary output = %q, want %q", got, fieldWriteSitesWant)
	}
}
