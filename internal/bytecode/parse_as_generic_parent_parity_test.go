package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAs_GenericParentFieldsParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/stdlib/parse_as_generic_parent_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "parse_as_generic_parent_donor.gb"), donor, 0o644); err != nil {
		t.Fatal(err)
	}
	source := `
import io;
import json;
import parse_as_generic_parent_donor as donor;
enum Color { Red, Blue }
class Leaf { int size; }
class LeafBox extends donor.Box<Leaf> {}
class DonorLeafBox extends donor.Box<donor.Leaf> {}
class DeepPair extends donor.Pair<string, Leaf> {}
class Swapped<B, A> extends donor.Pair<B, list<A>> {}
class SwappedHolder { Swapped<int, Leaf> held; }
class FloatBox extends donor.Box<float> {}
class ColorBox extends donor.Box<Color> {}
class ShadeBox extends donor.Box<donor.Shade> {}
class NestedBox extends donor.Box<donor.Box<Leaf>> {}
class UnionBox extends donor.Box<Leaf|int> {}
class BuiltLeaf extends donor.Built<Leaf> {}
class LeafHolder { donor.Box<Leaf> held; }
class FloatHolder { donor.Box<float> held; }

func show(string text, any target): void {
    try { io.println(json.stringify(json.parseAs(text, target))); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
}
show("{\"item\":{\"size\":1},\"many\":[{\"size\":2}]}", LeafBox);
show("{\"item\":{\"text\":\"t\"}}", DonorLeafBox);
show("{\"held\":{\"first\":6,\"item\":[{\"size\":7}]}}", SwappedHolder);
show("{\"held\":{\"item\":{\"size\":4}}}", LeafHolder);
show("{\"item\":1.5}", FloatBox);
show("{\"held\":{\"item\":1.5}}", FloatHolder);
show("{\"item\":{\"item\":{\"size\":8}}}", NestedBox);
show("{\"item\":{\"size\":10}}", BuiltLeaf);
show("{\"item\":{\"size\":\"no\"}}", LeafBox);
show("{\"item\":\"Purple\"}", ColorBox);
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	want := `{"item":{"size":1},"many":[{"size":2}],"maybe":null}
{"item":{"text":"t"},"many":[],"maybe":null}
{"held":{"first":6,"item":[{"size":7}],"many":[],"maybe":null}}
{"held":{"item":{"size":4},"many":[],"maybe":null}}
{"item":1.5,"many":[],"maybe":null}
{"held":{"item":1.5,"many":[],"maybe":null}}
{"item":{"item":{"size":8},"many":[],"maybe":null},"many":[],"maybe":null}
{"item":{"size":10}}
TypeError cannot assign string to int field Leaf.size
RuntimeError deserialize ColorBox: field "item": Color has no case for "Purple"
`
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q", ev, vm)
	}
}
