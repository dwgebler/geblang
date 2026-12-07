package bytecode_test

import "testing"

func TestParityImportedModuleRunsCodeBelowInitInOrder(t *testing.T) {
	lib := `module init_order_lib;
let trail = ["above"];
init {
    trail.push("init");
    trail.push(late());
}
let below = mark("below");
func late(): string { return "late"; }
func mark(string s): string { trail.push(s); return s; }
class Later { func tag(): string { return "class"; } }
export func snapshot(): string { return "${trail} ${below} ${Later().tag()}"; }
`
	main := `import io;
import init_order_lib;
io.println(init_order_lib.snapshot());
`
	want := `["above", "init", "late", "below"] below class
`
	ev, vm := parityModuleOutputs(t, map[string]string{"init_order_lib.gb": lib}, main)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityTrailingInitRunsAfterCodeBelowFirstInit(t *testing.T) {
	source := `module app;
import io;
list<string> order = ["above"];
init { order.push("init"); }
let after = mark("below");
func mark(string s): string { order.push(s); return s; }
class Late { func name(): string { return "class"; } }
export func main(): void {
    order.push(Late().name());
    io.println("${order} ${after}");
}
init { main(); }
`
	want := `["above", "init", "below", "class"] below
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
