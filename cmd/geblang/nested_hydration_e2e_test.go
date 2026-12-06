package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const nestedHydrationE2ELeaf = "module hydleaf;\nexport class Part {\n    int v = 0;\n}\n"

const nestedHydrationE2EDonor = `module hyddonor;
import json;
import hydleaf as parts;

export enum Tone: string {
    Warm = "warm",
    Cold = "cold"
}

export class Crate<T> {
    ?T item = null;
}

export class Store {
    dict<string, list<parts.Part>> bins = {};
    dict<string, dict<string, Tone>> tones = {};
}

export func parse(string text, any target): any {
    return json.parseAs(text, target);
}
`

const nestedHydrationE2EBody = `
enum Color { Red, Green }

class Leaf {
    int n = 0;
}

class Box<T> {
    ?T item = null;
}

class Sub extends hyddonor.Store {
    list<list<Leaf>> rows = [];
    dict<string, list<Color>> colors = {};
    Box<hyddonor.Crate<Leaf>> deep = Box<hyddonor.Crate<Leaf>>();
    Box<Part> part = Box<Part>();
}
`

const nestedHydrationE2ERun = `    let text = "{\"bins\":{\"b\":[{\"v\":9}]},\"rows\":[[{\"n\":1}]],\"colors\":{\"c\":[\"Green\"]},\"deep\":{\"item\":{\"item\":{\"n\":5}}},\"part\":{\"item\":{\"v\":4}}}";
    let a = json.parseAs(text, Sub);
    let b = hyddonor.parse(json.stringify(a), Sub);
    let y = yaml.parseAs(yaml.stringify(b), Sub);
    io.println("${reflect.className(y.bins["b"][0])} ${y.bins["b"][0].v} ${reflect.className(y.rows[0][0])} ${y.colors} ${reflect.className(y.deep.item)} ${y.deep.item.item.n} ${reflect.className(y.part.item)} ${y.part.item.v}");
    let store = json.parseAs("{\"tones\":{\"x\":{\"y\":\"cold\"}}}", hyddonor.Store);
    io.println("${store.tones}");
`

const nestedHydrationE2EWant = "Part 9 Leaf {\"c\": [Color.Green]} Crate 5 Part 4\n{\"x\": {\"y\": Tone.Cold}}"

const nestedHydrationE2EImports = "import io;\nimport json;\nimport yaml;\nimport reflect;\nimport hyddonor;\nfrom hydleaf import Part;\n"

// TestNestedHydrationCachedRun covers a fresh and a .gbc-cached run of an entry script.
func TestNestedHydrationCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "hydleaf.gb", nestedHydrationE2ELeaf)
	writeXMLDictFile(t, dir, "hyddonor.gb", nestedHydrationE2EDonor)
	writeXMLDictFile(t, dir, "main.gb", nestedHydrationE2EImports+nestedHydrationE2EBody+
		"func main(): void {\n"+nestedHydrationE2ERun+"}\nmain();\n")
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != nestedHydrationE2EWant {
			t.Fatalf("run %d output = %q, want %q", run, got, nestedHydrationE2EWant)
		}
	}
}

// TestNestedHydrationBuiltBinary covers a geblang build binary.
func TestNestedHydrationBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeXMLDictFile(t, dir, "hydleaf.gb", nestedHydrationE2ELeaf)
	writeXMLDictFile(t, dir, "hyddonor.gb", nestedHydrationE2EDonor)
	writeXMLDictFile(t, dir, "app.gb", "module app;\n"+nestedHydrationE2EImports+nestedHydrationE2EBody+
		"export func main(): int {\n"+nestedHydrationE2ERun+"    return 0;\n}\n")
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
	if got := strings.TrimSpace(string(combined)); got != nestedHydrationE2EWant {
		t.Errorf("built binary output = %q, want %q", got, nestedHydrationE2EWant)
	}
}
