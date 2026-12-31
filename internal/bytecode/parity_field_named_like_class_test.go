package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFieldNamedLikeItsClassOrAMethod(t *testing.T) {
	dir := t.TempDir()
	remote := "module remote;\nexport class Held {\n    string held;\n    func Held(string held) { this.held = held; }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "remote.gb"), []byte(remote), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import remote;
from remote import Held;
class Data {
    bytes data;
    func Data(bytes data) { this.data = data; }
    func size(): int { return this.data.length(); }
}
class SubData extends Data {
    func SubData(bytes data) { parent(data); }
    func first(): int { return this.data.slice(0, 1).length(); }
}
class Item<T> {
    T item;
    func Item(T item) { this.item = item; }
}
class Mixed {
    int Size = 3;
    static string conf = "conf";
    func size(): int { return 7; }
    static func Conf(): string { return "method"; }
}
class RemoteSub extends remote.Held {
    func RemoteSub(string held) { parent(held); }
    func loud(): string { return this.held.upper(); }
}
let d = Data(bytes.fromHex("0102"));
io.println(d.data.slice(0, 1).toHex());
d.data = bytes.fromHex("030405");
let held = d.data;
io.println("${held.length()} ${d.size()} ${SubData(held).data.length()} ${SubData(held).first()}");
io.println(Item<string>("q").item.upper());
let m = Mixed();
io.println("${m.Size.toString()} ${m.size()} ${Mixed.conf.upper()} ${Mixed.Conf()}");
io.println(Held("a").held.upper() + RemoteSub("b").held.upper() + RemoteSub("c").loud());
`

	evaluator, vm := parityOutputsModulesDir(t, dir, source)

	want := "01\n3 3 3 1\nQ\n3 7 CONF method\nABC\n"
	if evaluator != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", evaluator, vm, want)
	}
}
