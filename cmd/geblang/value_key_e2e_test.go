package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type valueKeyCase struct {
	modules map[string]string
	imports string
	body    string
	want    string
}

func writeValueKeyFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// runValueKeyCase covers a cold VM run, a .gbc-cached run, the evaluator and a geblang build binary.
func runValueKeyCase(t *testing.T, c valueKeyCase) {
	t.Helper()
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeValueKeyFiles(t, dir, c.modules)
	writeValueKeyFiles(t, dir, map[string]string{"main.gb": c.imports + "func main(): void {\n" + c.body + "}\nmain();\n"})
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != c.want {
			t.Fatalf("%v output = %q, want %q", args, got, c.want)
		}
	}
	app := t.TempDir()
	writeValueKeyFiles(t, app, c.modules)
	writeValueKeyFiles(t, app, map[string]string{
		"geblang.yaml": "name: app\nversion: 0.0.0\n",
		"app.gb":       "module app;\n" + c.imports + "export func main(): int {\n" + c.body + "    return 0;\n}\n",
	})
	out := filepath.Join(app, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, ".")
	build.Dir = app
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build failed: %v\n%s", err, combined)
	}
	run := exec.Command(out)
	run.Dir = t.TempDir()
	combined, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("run built binary: %v\n%s", err, combined)
	}
	if got := strings.TrimSpace(string(combined)); got != c.want {
		t.Fatalf("built binary output = %q, want %q", got, c.want)
	}
}

func TestCompositeKeySeparatorsE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{"keys.gb": `module keys;

@immutable
export class Pair {
    string x;
    string y;
    func Pair(string x, string y) { this.x = x; this.y = y; }
}

export func keyed(): dict<any, int> { return {["a", "b"]: 1, ["a,sb"]: 2}; }
export func pairs(): set<Pair> { return {Pair("a,y=sb", "c"), Pair("a", "b,y=sc")}; }
`},
		imports: "import io;\nimport keys as k;\nfrom keys import Pair;\n\n",
		body: `    let keyed = k.keyed();
    let local = [{"a": "b=sc"}, {"a=sb": "c"}, {"a", "b"}, {"a,sb"}] as set;
    io.println("${keyed.length()} ${keyed[["a,sb"]]} ${k.pairs().length()} ${k.pairs().contains(Pair("a", "b,y=sc"))} ${local.length()}");
`,
		want: "2 2 2 true 4",
	})
}

const sameNamedKeysModule = `@immutable
export class Point {
    int x;
    func Point(int x) { this.x = x; }
}

export class Box {
    int v;
    func Box(int v) { this.v = v; }
}

export enum Role { Admin, User }
`

func TestSameNamedTypeKeysE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{
			"home.gb": "module home;\n\n" + sameNamedKeysModule + "\nexport func remaining(list<any> values, list<any> drop): list<any> { return values.difference(drop); }\n",
			"twin.gb": "module twin;\n\n" + sameNamedKeysModule,
		},
		imports: "import io;\nimport home as h;\nimport twin as w;\nfrom home import Point, Box;\n\n",
		body: `    let points = [h.Point(1), w.Point(1), Point(1)] as set;
    let diff = [h.Box(1)].difference([w.Box(1)]).length();
    let same = h.remaining([Box(1)], [h.Box(1)]).length();
    let roles = [[h.Role.Admin]].difference([[w.Role.Admin]]).length();
    io.println("${points.length()} ${h.Box(1) == w.Box(1)} ${h.Box(1) == Box(1)} ${diff} ${same} ${roles}");
`,
		want: "2 false true 1 0 1",
	})
}

func TestModuleValueKeysE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{
			"target.gb": "module target;\n\nexport func ping(): string { return \"pong\"; }\n",
			"relay.gb":  "module relay;\n\nimport reflect;\nimport target as relayed;\n\nexport func target(): any { return reflect.module(\"relayed\"); }\n",
		},
		imports: "import io;\nimport reflect;\nimport target;\nimport target as t;\nimport relay as r;\n\n",
		body: `    dict<any, int> keyed = {};
    keyed[reflect.module("target")] = 1;
    keyed[reflect.module("t")] = 2;
    keyed[r.target()] = 3;
    keyed[reflect.module("r")] = 4;
    io.println("${keyed.length()} ${keyed[reflect.module("t")]} ${reflect.module("target") == r.target()}");
`,
		want: "2 3 true",
	})
}

func TestSameNamedTypeMessagesE2E(t *testing.T) {
	runValueKeyCase(t, valueKeyCase{
		modules: map[string]string{
			"home.gb": "module home;\n\n" + sameNamedKeysModule + "\nexport func collect(any v): set<Role> {\n    set<any> s = {v};\n    return s;\n}\n",
			"twin.gb": "module twin;\n\n" + sameNamedKeysModule,
		},
		imports: "import io;\nimport home as h;\nimport twin as w;\n\n",
		body: `    try {
        h.collect(w.Role.Admin);
    } catch (TypeError e) {
        io.println(e.message);
    }
`,
		want: "collect expects set<home.Role> return, got set<twin.Role>",
	})
}
