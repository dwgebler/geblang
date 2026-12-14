package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenericReceiverMethodsAcrossCheckedRuntimePaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for _, name := range []string{"receiver_binding_donor", "receiver_binding_probe"} {
		source, err := os.ReadFile("../../tests/generics/" + name + ".gb")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".gb"), source, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "geblang.yaml"), []byte("name: receiver_check\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(dir, "main.gb")
	valid := `module main;
import io;
import receiver_binding_probe as probe;
export func main(list<string> args): void { probe.verify(); io.println("receiver-bindings-ok"); }
`
	if err := os.WriteFile(entry, []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(executable string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		got, err := cmd.CombinedOutput()
		return string(got), err
	}
	for _, args := range [][]string{{"-m", "main"}, {"-m", "main"}, {"--disable-vm", "-m", "main"}} {
		if got, err := run(bin, args...); err != nil || got != "receiver-bindings-ok\n" {
			t.Fatalf("%v: %v\n%s", args, err, got)
		}
	}
	if _, err := os.Stat(cacheRoot); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "receiver-check")
	if got, err := run(bin, "build", "--entry", "main", "--out", out, dir); err != nil {
		t.Fatalf("build: %v\n%s", err, got)
	}
	if got, err := run(out); err != nil || got != "receiver-bindings-ok\n" {
		t.Fatalf("built run: %v\n%s", err, got)
	}

	for name, body := range map[string]string{
		"local":                `Local<int>().add("bad");`,
		"imported":             `donor.Bag<int>().add("bad");`,
		"inherited":            `donor.IntBag().add("bad");`,
		"own subclass":         `donor.NestedBag<int>().one("bad");`,
		"static inherited":     `donor.IntBag.identity("bad");`,
		"mixed method generic": `donor.Bag<int>().choose<string>("bad", "label");`,
		"nested":               `donor.NestedBag<int>().add(["bad"]);`,
		"named":                `donor.Bag<int>().add(value: "bad");`,
	} {
		t.Run(name, func(t *testing.T) {
			invalid := `module main;
import io;
import receiver_binding_donor as donor;
class Local<T> { func add(T value): void {} }
export func main(list<string> args): void { io.println("MUST_NOT_RUN"); ` + body + ` }
`
			if err := os.WriteFile(entry, []byte(invalid), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{
				{"check", "--strict", entry}, {"-m", "main"}, {"--disable-vm", "-m", "main"},
				{"build", "--entry", "main", "--out", out, dir},
			} {
				got, err := run(bin, args...)
				if err == nil || !strings.Contains(got, " for parameter 'value', got ") || strings.Contains(got, "MUST_NOT_RUN") {
					t.Fatalf("known mismatch was not rejected before execution for %v: %v\n%s", args, err, got)
				}
			}
		})
	}
}
