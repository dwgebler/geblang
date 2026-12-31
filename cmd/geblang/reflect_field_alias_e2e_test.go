package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFieldTypedThroughAliasAcrossCachedAndBuiltRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: fieldalias\n",
		"inner.gb":     "module inner;\nexport class Address { string city = \"\"; }\n",
		"facade.gb":    "module facade;\nimport inner;\nexport type Place = inner.Address;\ntype Hidden = inner.Address;\nexport interface HasHome { ?Hidden second; }\n",
		"main.gb": `module main;
import facade;
import inner;
import io;
import json;
import reflect;

class Holder { ?facade.Place home = null; }
class Taken implements facade.HasHome { }

export func main(list<string> args): void {
    io.println(reflect.fields(Holder)[0]["class"] == inner.Address);
    io.println(json.parseAs("{\"home\": {\"city\": \"Leeds\"}}", Holder).home.city);
    io.println(reflect.fields(Taken)[0]["class"] == inner.Address);
    io.println(json.parseAs("{\"second\": {\"city\": \"Hull\"}}", Taken).second.city);
}
`,
	}
	for file, content := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(executable string, args ...string) string {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		got, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", executable, args, err, got)
		}
		return string(got)
	}
	want := "true\nLeeds\ntrue\nHull\n"
	for _, args := range [][]string{{"-m", "main"}, {"-m", "main"}, {"--disable-vm", "-m", "main"}} {
		if got := run(bin, args...); got != want {
			t.Fatalf("%v: got %q, want %q", args, got, want)
		}
	}
	out := filepath.Join(dir, "fieldalias")
	run(bin, "build", "--entry", "main", "--out", out, dir)
	if got := run(out); got != want {
		t.Fatalf("built: got %q, want %q", got, want)
	}
}
