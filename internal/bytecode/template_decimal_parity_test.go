package bytecode_test

import "testing"

func TestParityTemplateDecimalData(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import template;
class Item {
    decimal price;
    func Item(decimal price) { this.price = price; }
}
decimal p = 3.14159;
io.println(template.renderString("{{.p}} {{printf \"%T\" .p}} {{.item.price}} {{printf \"%T\" .item.price}} {{range .ps}}{{.}};{{end}}", {"p": p, "item": Item(1.25), "ps": [0.5]}));
`)
	want := "3.14159 string 1.25 string 0.5;\n"
	if ev != want || vm != want {
		t.Fatalf("template decimals:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
