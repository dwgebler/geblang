package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const constructionFastPathsDonor = `module cfpdonor;

export class Remote {
    string label;
    list<string> seen = [];
    func Remote(string label) {
        this.seen.push("remote");
        this.label = label;
    }
}
`

const constructionFastPathsSource = `import io;
import cfpdonor;

class Item {
    int id;
    list<string> tags = [];
    dict<string, int> counts = {};
    func Item(int id, list<string> tags) {
        this.id = id;
        this.tags = tags;
        this.counts[tags[0]] = id;
    }
}

class Shape {
    string name;
    int sides = 0;
    list<string> log = [];
    func Shape(string name) {
        this.log.push("shape ${this.sides}");
        this.name = name;
    }
}

class Square extends Shape {
    float size;
    func Square(float size) {
        parent("square");
        this.sides = 4;
        this.size = size;
    }
}

class Tile extends Square {
    func Tile() { parent(2); }
}

class Scaled {
    float factor;
    func Scaled(float factor) { this.factor = factor; }
    func Scaled(string text) { this.factor = text.toFloat(); }
}

class Doubled extends Scaled {
    func Doubled(string text) {
        parent(text);
        this.factor = this.factor * 2;
    }
}

class Box<T> {
    list<T> items = [];
    func Box(list<T> items) { this.items = items; }
}

class IntBox extends Box<int> {
    func IntBox() { parent([1, 2]); }
}

class Local extends cfpdonor.Remote {
    func Local() {
        parent("local");
        this.seen.push("local");
    }
}

let a = Item(1, ["a"]);
let b = Item(2, ["b"]);
a.tags.push("x");
io.println("${a.tags} ${b.tags} ${a.counts} ${b.counts}");
let t = Tile();
io.println("${t.name} ${t.sides} ${t.size} ${t.log}");
io.println("${Doubled("1.5").factor}");
let box = IntBox();
try {
    box.items.push("three");
} catch (TypeError e) {
    io.println("typed");
}
let l = Local();
io.println("${l.label} ${l.seen}");
`

func TestConstructionFastPaths_MatchOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cfpdonor.gb"), []byte(constructionFastPathsDonor), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, constructionFastPathsSource)

	want := "[\"a\", \"x\"] [\"b\"] {\"a\": 1} {\"b\": 2}\n" +
		"square 4 2 [\"shape 0\"]\n" +
		"3\n" +
		"typed\n" +
		"local [\"remote\", \"local\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
