package bytecode_test

import (
	"path/filepath"
	"testing"
)

func TestParityIntLiteralsToRuntimeResolvedCallees(t *testing.T) {
	dir, err := filepath.Abs("../../tests/functions")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import int_literal_callee_shapes_donor as donor;
class Savings extends donor.Account {
    func Savings() { parent(balance: 5); }
    func deposit(): decimal { return parent.add(fee: 1, amount: 3); }
}
let local = func(float x): float { return x * 2.0f; };
let named = func(decimal x, decimal y = 1.0): decimal { return x + y; };
let add = donor.Account(1.0).add;
io.println([local(3), named(y: 2, x: 3), donor.makeDoubler()(4)]);
io.println([donor.Account(1.0).add(2), donor.Account(1.0).add(amount: 2, fee: 1), donor.Account.open(7).balance, add(5)]);
io.println([Savings().balance, Savings().deposit(), donor.Holder<float>(1.0f).put(3)]);
func captured(): list<any> {
    decimal base = 10.0;
    let shift = func(decimal x, decimal y = 0.0): decimal { return x + y + base; };
    return [shift(3), shift(y: 2, x: 1), donor.makeOffsetter()(3)];
}
io.println(captured());
`)
	want := "[6, 5.0, 8]\n[3.0, 2.0, 7.0, 6.0]\n[5.0, 7.0, 3]\n[13.0, 13.0, 4.0]\n"
	if ev != want || vm != want {
		t.Fatalf("int literal callees:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
