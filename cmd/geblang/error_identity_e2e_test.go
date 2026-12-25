package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestErrorIdentityAcrossCachedAndBuiltPaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: erroridentity\nversion: 0.0.1\n",
		"app.gb": `module app;
import io;
import json;
import iusers;
import iorders as o;
from iorders import NotFound;
class ParseError extends Error {}
enum Color { Red, Paid(int) }
func clause(func(): any body): string {
    try { body(); return "ok"; }
    catch (NotFound e) { return "orders"; }
    catch (iusers.NotFound e) { return "users"; }
    catch (ParseError e) { return "app parse"; }
    catch (o.ParseError e) { return "orders parse"; }
    catch (RuntimeError e) { return "runtime"; }
}
export func main(list<string> args): int {
    io.println([
        clause(func(): any { return iusers.find(); }),
        clause(func(): any { throw o.Child("x"); }),
        clause(func(): any { throw NotFound("x"); }),
        clause(func(): any { throw ParseError("x"); }),
        clause(func(): any { throw o.ParseError("x"); }),
        clause(func(): any { return json.parse("{"); }),
        iusers.handles(func(): any { throw NotFound("x"); })
    ]);
    any paid = iusers.Color.Paid(4);
    io.println(match (paid) { case Color.Paid(int n) => "app"; case iusers.Color.Paid(int n) => "users ${n}"; default => "none"; });
    return 0;
}
`,
		"iusers.gb": `module iusers;
export class NotFound extends Error {}
export enum Color { Red, Paid(int) }
export func find(): string { throw NotFound("users"); }
export func handles(func(): any body): string {
    try { body(); return "ok"; } catch (NotFound e) { return "own"; } catch (Error e) { return "other"; }
}
`,
		"iorders.gb": `module iorders;
import iusers;
export class NotFound extends Error {}
export class ParseError extends Error {}
export class Child extends iusers.NotFound {}
`,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	want := `["users", "users", "orders", "app parse", "orders parse", "runtime", "other"]` + "\nusers 4\n"
	for _, check := range []struct {
		name string
		args []string
	}{
		{name: "cold VM", args: []string{"app.gb"}},
		{name: "cached VM", args: []string{"app.gb"}},
		{name: "evaluator", args: []string{"--disable-vm", "app.gb"}},
	} {
		if got := run(bin, check.args...); got != want {
			t.Fatalf("%s: got %q, want %q", check.name, got, want)
		}
	}
	if _, err := os.Stat(cacheRoot); err != nil {
		t.Fatalf("bytecode cache: %v", err)
	}
	out := filepath.Join(dir, "erroridentity")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, dir)
	if built, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
