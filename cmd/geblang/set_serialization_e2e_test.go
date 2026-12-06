package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const setSerializationE2EDonor = `module setdonor;
import json;

export enum Size { Small, Large }

export class Part {
    int v = 0;
}

export class Bag {
    set<Size> sizes = [] as set;
}

export class Crate {
    set<Part> parts = [] as set;
}

export func parse(string text, any target): any {
    return json.parseAs(text, target);
}
`

const setSerializationE2EBody = `
class Sub extends setdonor.Crate {
    dict<string, set<int>> byKey = {};
}
`

const setSerializationE2ERun = `    let s = Sub();
    let p = setdonor.Part();
    p.v = 3;
    s.parts = [p] as set;
    s.byKey = {"k": [2, 1] as set};
    let text = json.stringify(s);
    let back = setdonor.parse(text, Sub);
    let y = yaml.parseAs(yaml.stringify(back), Sub);
    let bag = setdonor.parse("{\"sizes\":[\"Large\",\"Small\"]}", setdonor.Bag);
    io.println("${text} ${reflect.className(y.parts.toList()[0])} ${y.byKey} ${bag.sizes} ${json.stringify(bag)}");
`

const setSerializationE2EWant = "{\"byKey\":{\"k\":[1,2]},\"parts\":[{\"v\":3}]} Part {\"k\": set{1, 2}} set{Size.Large, Size.Small} {\"sizes\":[\"Large\",\"Small\"]}"

const setSerializationE2EImports = "import io;\nimport json;\nimport yaml;\nimport reflect;\nimport setdonor;\n"

// TestSetSerializationCachedRun covers a fresh and a .gbc-cached run of an entry script.
func TestSetSerializationCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "setdonor.gb", setSerializationE2EDonor)
	writeXMLDictFile(t, dir, "main.gb", setSerializationE2EImports+setSerializationE2EBody+
		"func main(): void {\n"+setSerializationE2ERun+"}\nmain();\n")
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != setSerializationE2EWant {
			t.Fatalf("run %d output = %q, want %q", run, got, setSerializationE2EWant)
		}
	}
}

// TestSetSerializationBuiltBinary covers a geblang build binary.
func TestSetSerializationBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeXMLDictFile(t, dir, "setdonor.gb", setSerializationE2EDonor)
	writeXMLDictFile(t, dir, "app.gb", "module app;\n"+setSerializationE2EImports+setSerializationE2EBody+
		"export func main(): int {\n"+setSerializationE2ERun+"    return 0;\n}\n")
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
	if got := strings.TrimSpace(string(combined)); got != setSerializationE2EWant {
		t.Errorf("built binary output = %q, want %q", got, setSerializationE2EWant)
	}
}
