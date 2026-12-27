package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTypeParameterNamedLikeAType_ValuesAreCheckedWhileRunning(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	types := []struct{ name, declaration, right string }{
		{"class", "interface Shape { func n(): string; }\nclass Item implements Shape { func n(): string { return \"fits\"; } }", "Item()"},
		{"interface", "interface Shape { func n(): string; }\ninterface Item extends Shape { }\nclass Real implements Item { func n(): string { return \"fits\"; } }", "Real()"},
		{"enum", "interface Shape { func n(): string; }\nenum Item implements Shape { One; func n(): string { return \"fits\"; } }", "Item.One"},
		{"error", "class Shape extends Error { func Shape() { parent(\"m\"); } func n(): string { return \"fits\"; } }\nclass Item extends Shape { func Item() { parent(); } }", "Item()"},
	}
	forms := []struct{ name, code string }{
		{"assignment", "func use<Item>(Item u): string { Shape s = u; return s.n(); }"},
		{"argument", "func take(Item s): string { return s.n(); }\nfunc use<Item>(Item u): string { return take(u); }"},
		{"wider argument", "func take(Shape s): string { return s.n(); }\nfunc use<Item>(Item u): string { return take(u); }"},
		{"return", "func give<Item>(Item u): Shape { return u; }\nfunc use(any u): string { return give(u).n(); }"},
		{"closure", "func use<Item>(Item u): string { let read = func(): string { Shape s = u; return s.n(); }; return read(); }"},
		{"class parameter", "class Box<Item> { Item v; func Box(Item v) { this.v = v; } func read(): string { Shape s = this.v; return s.n(); } }\nfunc use(any u): string { return Box(u).read(); }"},
	}
	const wrong = "class Other { func n(): string { return \"wrong\"; } }\n"
	report := func(value string) string {
		return fmt.Sprintf("try { io.println(use(%s)); } catch (TypeError e) { io.println(\"TypeError\"); }\n", value)
	}
	exported := func(code string) string {
		for _, word := range []string{"interface ", "class ", "enum ", "func "} {
			code = strings.ReplaceAll("\n"+code, "\n"+word, "\nexport "+word)[1:]
		}
		return code
	}
	for _, typ := range types {
		for _, form := range forms {
			names := "Shape, Item"
			if typ.name == "interface" {
				names += ", Real"
			}
			calls := report(typ.right) + report("Other()")
			places := map[string]map[string]string{
				"local": {"main.gb": "import io;\n" + typ.declaration + "\n" + wrong + form.code + "\n" + calls},
				"imported type": {
					"lib.gb":  "module lib;\n" + exported(typ.declaration) + "\n",
					"main.gb": "import io;\nfrom lib import " + names + ";\n" + wrong + form.code + "\n" + calls,
				},
				"imported generic": {
					"lib.gb":  "module lib;\n" + exported(typ.declaration+"\n"+form.code) + "\n",
					"main.gb": "import io;\nfrom lib import use, " + names + ";\n" + wrong + calls,
				},
			}
			for place, files := range places {
				t.Run(typ.name+" "+form.name+" "+place, func(t *testing.T) {
					dir := t.TempDir()
					for name, source := range files {
						if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
							t.Fatal(err)
						}
					}
					for _, args := range [][]string{{"main.gb"}, {"--vm-strict", "main.gb"}, {"--disable-vm", "main.gb"}} {
						cmd := exec.Command(bin, args...)
						cmd.Dir = dir
						output, err := cmd.CombinedOutput()
						if err != nil || string(output) != "fits\nTypeError\n" {
							t.Fatalf("%v: error %v, output %q", args, err, output)
						}
					}
				})
			}
		}
	}
}
