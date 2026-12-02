package bytecode_test

import "testing"

func TestEnumGeneratorReceiverDoesNotLeakOnBothBackends(t *testing.T) {
	source := `import io;
enum E { A; func g(): int { yield 1; } async func later(): int { return 2; } }
class K { string name = "k"; func show(): string { return this.name; } }
let gen = E.A.g();
let f = K().show;
io.println(f());
let task = E.A.later();
let h = K().show;
io.println(h());
io.println(await task);
`
	ev, vm := parityModuleOutputs(t, map[string]string{}, source)
	want := "k\nk\n2\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
