package bytecode_test

import "testing"

func TestParityParseAsBuildsConstructorArgumentsByParameterType(t *testing.T) {
	// Arrange
	source := `import io;
import json;
enum Status: string { Paid = "paid" }
class Customer { string id; }
class Base { any _v; func Base(Customer owner) { this._v = owner; } func v(): any { return this._v; } }
class Child extends Base { func Child(Customer boss) { parent(boss); } }
class Many { any _v; func Many(Status s, list<string|Customer> all) { this._v = [s, all[0], all[1]]; } func v(): any { return this._v.map(func(any x): string { return typeof(x) as string; }); } }
class Raw { Customer owner; func Raw(dict<string, any> owner) { this.owner = Customer(); this.owner.id = "r"; } func v(): any { return this.owner.id; } }
func show(any target, string body): void {
    try { any r = json.parseAs(body, target); io.println("${typeof(r.v())} ${r.v()}"); }
    catch (Error e) { io.println("${e.class}: ${e.message}"); }
}
show(Base, "{\"owner\":{\"id\":\"a\"}}");
show(Child, "{\"boss\":{\"id\":\"a\"}}");
show(Many, "{\"s\":\"paid\",\"all\":[\"a\",{\"id\":\"b\"}]}");
show(Raw, "{\"owner\":{\"id\":\"a\"}}");
show(Base, "{\"owner\":{}}");
show(Base, "{\"owner\":5}");
`
	want := `Customer <Customer>
Customer <Customer>
list ["Status", "string", "Customer"]
string r
MissingFieldError: Customer.id is required (at owner.id)
TypeError: Base expects Customer for parameter 'owner', got int
`

	// Act
	evaluated, compiled := parityOutputs(t, source)

	// Assert
	if evaluated != want || compiled != want {
		t.Fatalf("evaluator:\n%s\nVM:\n%s\nwant:\n%s", evaluated, compiled, want)
	}
}
