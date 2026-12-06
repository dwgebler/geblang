package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckInterfacesReachedThroughAliases(t *testing.T) {
	dir := t.TempDir()
	donor := `module adonor;
export interface Holder<T> {
    func take(T v): string { return "took"; }
}
export interface Titled<A> extends Holder<A> {}
export type IntTitled = Titled<int>;
type LocalTitled = Titled<int>;
export class Direct implements LocalTitled {}
`
	if err := os.WriteFile(filepath.Join(dir, "adonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	prelude := `import adonor;
from adonor import IntTitled;
type Mine = adonor.Titled<int>;
type Chained = Mine;
interface Fixed extends adonor.IntTitled {}
interface FromAlias extends IntTitled {}
interface LocalAlias extends Chained {}
class ViaAlias implements Fixed {}
class ViaFrom implements FromAlias {}
class ViaLocal implements LocalAlias {}
class Implementing implements adonor.IntTitled {}
class ImplementingMine implements Mine {}
Fixed fx = ViaAlias();
`
	valid := prelude + `let a = [ViaAlias().take(1), ViaFrom().take(1), ViaLocal().take(1), Implementing().take(1), ImplementingMine().take(1), adonor.Direct().take(1), fx.take(1)];
`
	if _, diags := Source(file, valid, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("valid calls must pass: %v", diags)
	}
	for _, call := range []string{
		`ViaAlias().take("s");`,
		`ViaFrom().take("s");`,
		`ViaLocal().take("s");`,
		`Implementing().take("s");`,
		`ImplementingMine().take("s");`,
		`adonor.Direct().take("s");`,
		`fx.take("s");`,
	} {
		_, diags := Source(file, prelude+call+"\n", classCheckOpts(dir))
		found := false
		for _, d := range diags {
			if d.Severity == SeverityError && strings.Contains(d.Message, "take expects int for parameter 'v', got string") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: want an argument diagnostic, got %v", call, diags)
		}
	}
	_, diags := Source(file, prelude+"ViaAlias().nope();\n", classCheckOpts(dir))
	found := false
	for _, d := range diags {
		found = found || (d.Severity == SeverityError && strings.Contains(d.Message, "ViaAlias has no method nope"))
	}
	if !found {
		t.Fatalf("want an unknown-method diagnostic through an alias, got %v", diags)
	}
}

func TestCheckClassParentsReachedThroughAliases(t *testing.T) {
	dir := t.TempDir()
	donor := `module cdonor;
export class Box<T> {
    func put(T v): string { return "put"; }
}
export type IntBox = Box<int>;
`
	if err := os.WriteFile(filepath.Join(dir, "cdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	prelude := `import cdonor;
class Root {
    func m(int v): int { return v; }
}
type Base = Root;
class Mid extends Base {}
class Ints extends cdonor.IntBox {}
class Raw extends cdonor.Box {}
`
	valid := prelude + "let a = [Mid().m(1), Ints().put(1), Raw().put(\"s\")];\n"
	if _, diags := Source(file, valid, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("valid calls must pass: %v", diags)
	}
	cases := map[string]string{
		`Mid().m("s");`:    "Mid.m expects int for parameter 'v', got string",
		`Ints().put("s");`: "Ints.put expects int for parameter 'v', got string",
		`Mid().zap();`:     "Mid has no method zap",
	}
	for call, want := range cases {
		_, diags := Source(file, prelude+call+"\n", classCheckOpts(dir))
		found := false
		for _, d := range diags {
			found = found || (d.Severity == SeverityError && strings.Contains(d.Message, want))
		}
		if !found {
			t.Fatalf("%s: want %q, got %v", call, want, diags)
		}
	}
}
