package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const genericResultDonor = `module gr_donor;
export class Product {
    string sku;
    func Product(string sku) { this.sku = sku; }
}
export class Basket<T> {
    list<T> items = [];
    ?T last = null;
    func add(T item): Basket<T> {
        this.items.push(item);
        return this;
    }
    func first(): T { return this.items[0]; }
    func all(): list<T> { return this.items; }
    func latest(): ?T { return this.last; }
}
export class ProductBasket extends Basket<Product> {}
`

const genericResultHeader = `import gr_donor as g;
from gr_donor import Basket, Product;
class Animal {}
class Dog extends Animal {
    func bark(): string { return "woof"; }
}
class Box<T> {
    T value;
    func Box(T value) { this.value = value; }
    func get(): T { return this.value; }
    func self(): Box<T> { return this; }
    func pet(): Animal { return Dog(); }
    static func make(): Box<int> { return Box<int>(7); }
}
class IntBox extends Box<int> {
    func IntBox(int v) { parent(v); }
}
func takeDog(Dog d): string { return "d"; }
any loose = "x";
`

func genericResultCheck(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gr_donor.gb"), []byte(genericResultDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), genericResultHeader+body, classCheckOpts(dir))
	return errorMessages(diags)
}

func TestCheckAcceptsGenericMethodResults(t *testing.T) {
	got := genericResultCheck(t, `
let b = Basket<Product>().add(Product("a"));
b.add(Product("b"));
b.add(loose);
let sku = b.first().sku;
int count = b.all().length();
?Product maybe = b.latest();
let box = Box<int>(1).self();
int n = box.get() + box.value + IntBox(2).self().get() + Box.make().get();
box.value = 3;
let pet = box.pet();
takeDog(pet);
Dog d = box.pet();
let swapped = Box<int>(1).self();
swapped = Box<string>("s");
swapped.value = "t";
`)
	if len(got) > 0 {
		t.Fatalf("generic method results that fit must not be rejected: %q", got)
	}
}

func TestCheckRejectsGenericMethodResultMismatches(t *testing.T) {
	got := genericResultCheck(t, `
let b = Basket<Product>().add(Product("a"));
b.add("KB-03");
Basket<Product>().add(Product("a")).add("KB-04");
let pb = g.ProductBasket().add(g.Product("p"));
pb.add("KB-05");
string s = b.first();
string t = b.latest();
list<string> l = b.all();
let first = b.first();
first.sku = 5;
let box = Box<int>(1).self();
string v = box.value;
box.value = "x";
string w = IntBox(2).self().get();
string m = Box.make().self().get();
`)
	want := []string{
		"Basket.add expects Product for parameter 'item', got string @22:3",
		"Basket.add expects Product for parameter 'item', got string @23:37",
		"Basket.add expects Product for parameter 'item', got string @25:4",
		"cannot assign Product to string s @26:14",
		"cannot assign ?Product to string t @27:14",
		"cannot assign list<Product> to list<string> l @28:20",
		"cannot assign int to string field Product.sku @30:7",
		"cannot assign int to string v @32:12",
		"cannot assign string to int field Box.value @33:5",
		"cannot assign int to string w @34:29",
		"cannot assign int to string m @35:30",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
