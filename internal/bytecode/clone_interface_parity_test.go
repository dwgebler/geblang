package bytecode_test

import "testing"

func TestParityDeepClonedInterfaceKeepsLocation(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import clone;
import reflect;
interface Shape {
    string label;
    func area(): int;
    func describe(): string { return "shape"; }
}
class Square implements Shape { func area(): int { return 4; } }
any copied = clone.deep(Shape);
io.println(reflect.location(copied));
io.println(reflect.interfaceMethods(copied));
any sq = clone.deep(Square);
io.println(sq().describe());
`)
	want := "{\"column\": 1, \"line\": 4, \"module\": \"\"}\n" +
		"[{\"doc\": null, \"name\": \"area\", \"parameters\": [], \"returnType\": \"int\"}]\n" +
		"shape\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
