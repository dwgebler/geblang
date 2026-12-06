package bytecode_test

import "testing"

const genericResultDonor = `module grdonor;
export class Product {
    string sku;
    func Product(string sku) { this.sku = sku; }
}
export class Basket<T> {
    list<T> items = [];
    ?T last = null;
    func add(T item): Basket<T> {
        this.items.push(item);
        this.last = item;
        return this;
    }
    func first(): T { return this.items[0]; }
    func all(): list<T> { return this.items; }
    func latest(): ?T { return this.last; }
}
export class ProductBasket extends Basket<Product> {}
`

const genericResultSource = `import io;
import grdonor as g;
from grdonor import Basket, Product;

class Box<T> {
    T value;
    func Box(T value) { this.value = value; }
    func get(): T { return this.value; }
    func self(): Box<T> { return this; }
    static func make(): Box<int> { return Box<int>(7); }
}
class IntBox extends Box<int> {
    func IntBox(int v) { parent(v); }
}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
any text = "x";
let b = Basket<Product>().add(Product("a"));
let pb = g.ProductBasket().add(g.Product("p")).add(g.Product("q"));
let box = Box<int>(1).self();
let inherited = IntBox(2).self();
let made = Box.make();
let first = b.first();
io.println(first.sku);
io.println(b.all().length());
io.println(b.latest().sku);
io.println(pb.first().sku + pb.all()[1].sku);
io.println(box.get() + box.value + inherited.get() + made.self().get());
io.println(attempt(func(): any { return b.add(text); }));
io.println(attempt(func(): any { return pb.add(text); }));
io.println(attempt(func(): any { return box.self().value = text; }));
io.println(attempt(func(): any { return Box<int>(1).self().self().get() + made.get(); }));
`

func TestParityGenericMethodResultsKeepReceiverBindings(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"grdonor.gb": genericResultDonor})
	ev, vm := parityOutputsModulesDir(t, dir, genericResultSource)
	want := "a\n1\na\npq\n11\n" +
		"Basket.add expects grdonor.Product for parameter 'item', got string\n" +
		"Basket.add expects grdonor.Product for parameter 'item', got string\n" +
		"cannot assign string to T (int) field Box.value\n" +
		"8\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
