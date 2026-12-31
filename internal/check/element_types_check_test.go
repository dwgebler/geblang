package check

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

const elementLib = `module lib;
export class Part {
    list<string> words = [];
    func size(): int { return 1; }
}
export class Big extends Part { func huge(): int { return 2; } }
export class Shelf<T> { list<T> items = []; func all(): list<T> { return this.items; } }
export func parts(): list<Part> { return []; }
`

func elementErrors(t *testing.T, body string, lint bool) []string {
	t.Helper()
	dir := t.TempDir()
	writeCheckModules(t, dir, map[string]string{"lib.gb": elementLib})
	file := filepath.Join(dir, "main.gb")
	src := "import lib;\nfunc run(list<lib.Part> parts, dict<string, lib.Part> named, list<int> numbers, set<lib.Part> unique, lib.Shelf<lib.Part> shelf, list<list<lib.Part>> grid, any loose): void {\n" + body + "\n}\n"
	options := classCheckOpts(dir)
	options.Lint = lint
	_, diags := Source(file, src, options)
	out := []string{}
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, fmt.Sprintf("%d: %s", d.Line-2, d.Message))
		}
	}
	return out
}

func TestCheck_MistakesOnElements_AreReported(t *testing.T) {
	cases := map[string]string{
		"parts[0].nope();":                                    "lib.Part has no method nope",
		"let p = parts[0]; p.nope();":                         "lib.Part has no method nope",
		"parts[0].words.nope();":                              "list has no method nope",
		"parts[0].words[0].nope();":                           "string has no method nope",
		"for (p in parts) { p.nope(); }":                      "lib.Part has no method nope",
		"for (p in parts) { p.words.nope(); }":                "list has no method nope",
		"for (p in parts) { p.size(1); }":                     "no matching overload for lib.Part.size: got (int)",
		"for (p in unique) { p.nope(); }":                     "lib.Part has no method nope",
		"for (p in parts.reversed()) { p.nope(); }":           "lib.Part has no method nope",
		"for (p in parts[0:2]) { p.nope(); }":                 "lib.Part has no method nope",
		"named[\"a\"].nope();":                                "lib.Part has no method nope",
		"for (k, p in named) { p.nope(); }":                   "lib.Part has no method nope",
		"for (k, p in named) { k.nope(); }":                   "string has no method nope",
		"for (k, p in named.items()) { p.nope(); }":           "lib.Part has no method nope",
		"for (p in named.values()) { p.nope(); }":             "lib.Part has no method nope",
		"for (entry in named) { entry.nope(); }":              "list has no method nope",
		"for (row in grid) { for (p in row) { p.nope(); } }":  "lib.Part has no method nope",
		"grid[0][0].nope();":                                  "lib.Part has no method nope",
		"shelf.items[0].nope();":                              "lib.Part has no method nope",
		"for (p in shelf.all()) { p.nope(); }":                "lib.Part has no method nope",
		"lib.parts()[0].nope();":                              "lib.Part has no method nope",
		"for (p in lib.parts()) { p.nope(); }":                "lib.Part has no method nope",
		"let all = lib.parts(); all[0].nope();":               "lib.Part has no method nope",
		"numbers[0].nope();":                                  "int has no method nope",
		"for (i in 0..3) { i.nope(); }":                       "int has no method nope",
		"let f = func(): string { return parts[0].size(); };": "cannot return int from <closure> returning string",
		"let n = numbers.pop() as int;":                       "cannot cast list to int",
		"let n = numbers as ?int;":                            "cannot cast list to int",
		"let n = numbers[0] as list<int>;":                    "cannot cast int to list",
		"let n = \"a\" as dict<string, int>;":                 "cannot cast string to dict",
	}
	for body, want := range cases {
		t.Run(body, func(t *testing.T) {
			got := elementErrors(t, body, true)

			if !slices.Equal(got, []string{"1: " + want}) {
				t.Errorf("got %v, want %q", got, want)
			}
		})
	}
}

func TestCheck_CorrectUseOfElements_IsNotReported(t *testing.T) {
	bodies := []string{
		"parts[0:1].length(); parts[0:1].reversed();",
		"if (parts[0] instanceof lib.Big) { parts[0].huge(); }",
		"for (p in parts) { if (!(p instanceof lib.Big)) { continue; } p.huge(); }",
		"for (p in parts) { let big = p instanceof lib.Big; if (big) { p.huge(); } }",
		"let p = parts[0]; let big = p instanceof lib.Big; if (big) { p.huge(); }",
		"for (p in parts) { p = lib.Big(); p.huge(); }",
		"(parts[0] as lib.Big).huge();",
		"for (entry in named) { entry[0]; entry.length(); }",
		"for (v in loose as list<any>) { v.anything(); }",
		"let mixed = [1]; for (m in mixed) { m.toString(); }",
		"let raw = lib.Shelf(); raw.items[0].anything();",
		"list<int|string> either = []; for (e in either) { e.toString(); }",
		"list<?lib.Part> maybe = []; if (maybe[0] != null) { maybe[0].size(); }",
		"let n = numbers[0] as string; let s = numbers as set<int>; let t = unique as list<lib.Part>; let u = loose as int; let v = \"5\" as int; let w = numbers as any;",
		"list<any> any1 = parts as list<any>; for (x in any1) { x.anything(); }",
	}
	for _, body := range bodies {
		t.Run(body, func(t *testing.T) {
			if got := elementErrors(t, body, true); len(got) != 0 {
				t.Errorf("reported %v", got)
			}
		})
	}
}

func TestCheck_MistakesOnElements_DoNotStopAProgram(t *testing.T) {
	got := elementErrors(t, "parts[0].nope(); for (p in parts) { p.nope(); } let n = numbers.pop() as int;", false)

	if len(got) != 0 {
		t.Errorf("reported without lint: %v", got)
	}
}

func TestCheck_FieldTestedWithInstanceof_MayUseTheSubclass(t *testing.T) {
	dir := t.TempDir()
	src := `class Row {}
class Sub extends Row { func only(): int { return 2; } }
class Has { Row row = Sub(); Row plain = Row(); }
func f(Has h): int { if (h.row instanceof Sub) { return h.row.only(); } return 0; }
func g(Has h): int { return h.plain.only(); }
`

	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))

	if len(diags) != 1 || diags[0].Line != 5 || diags[0].Message != "Row has no method only" {
		t.Errorf("got %v", diags)
	}
}
