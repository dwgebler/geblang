package bytecode_test

import "testing"

func TestTypeParameterConstraint_IsCheckedByDeclaringModule(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"one.gb": "module one;\nexport class Item {}\nexport enum Color { Red }\n",
		"two.gb": "module two;\nexport class Item {}\nexport enum Color { Red }\n",
		"con.gb": `module con;
import one;
export interface Shape { func area(): int; }
export interface Item {}
export class Impl implements Shape { func area(): int { return 1; } }
export func shape<T implements Shape>(T x): string { return "ok"; }
export func own<T implements Item>(T x): string { return "ok"; }
export func both<T implements Shape & Item>(T x): string { return "ok"; }
export class Box<T implements one.Item | int> { T v; func Box(T v) { this.v = v; } }
class Hidden implements Shape { func area(): int { return 2; } }
export func hidden(): any { return Hidden(); }
`,
	}
	main := `import con;
import http;
import io;
import one;
import two;
type S = con.Shape;
type U = con.Shape | int;
interface Item {}
class Sq implements con.Shape { func area(): int { return 4; } }
class Sub extends Sq {}
class SubImpl extends con.Impl {}
class SubItem extends one.Item {}
class Mine implements Item {}
class Theirs implements con.Item, con.Shape { func area(): int { return 4; } }
func item<T implements one.Item | one.Color>(T x): string { return "ok"; }
func alias<T implements U>(T x): string { return "ok"; }
class Holder { func m<T implements S>(T x): string { return "ok"; } static func s<T implements Request>(T x): string { return "ok"; } }
func t(callable f): string { try { return "${f()}"; } catch (TypeError e) { return "-"; } }
func row(string name, any v): void {
    io.println("${name}: ${t(() => con.shape(v))} ${t(() => con.own(v))} ${t(() => con.both(v))} ${t(() => item(v))} ${t(() => alias(v))} ${t(() => Holder().m(v))} ${t(() => Holder.s(v))} ${t(func(): any { con.Box(v); return "ok"; })}");
}
row("own class", Sq());
row("own subclass", Sub());
row("subclass of imported", SubImpl());
row("subclass of item", SubItem());
row("own interface", Mine());
row("imported interface", Theirs());
row("unexported", con.hidden());
row("one.Item", one.Item());
row("two.Item", two.Item());
row("one.Color", one.Color.Red);
row("two.Color", two.Color.Red);
row("request", http.Request({"path": "/"}));
row("int", 1);
try { item(two.Item()); } catch (TypeError e) { io.println(e.message); }
try { alias("s"); } catch (TypeError e) { io.println(e.message); }
`
	want := `own class: ok - - - ok ok - -
own subclass: ok - - - ok ok - -
subclass of imported: ok - - - ok ok - -
subclass of item: - - - ok - - - ok
own interface: - - - - - - - -
imported interface: ok ok ok - ok ok - -
unexported: ok - - - ok ok - -
one.Item: - - - ok - - - ok
two.Item: - - - - - - - -
one.Color: - - - ok - - - -
two.Color: - - - - - - - -
request: - - - - - - ok -
int: - - - - ok - - ok
type two.Item does not satisfy constraint one.Item|one.Color for type parameter T
type string does not satisfy constraint U for type parameter T
`

	// Act
	ev, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
