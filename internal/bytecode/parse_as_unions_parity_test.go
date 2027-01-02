package bytecode_test

import "testing"

func TestParityParseAsBuildsUnionMembers(t *testing.T) {
	// Arrange
	source := `import io;
import json;
enum Status: string { Paid = "paid" }
class Customer { string id = ""; }
class Card { string id = ""; }
type Ref = string | Customer;
class One { ?Ref v = null; }
class Listed { list<Ref>|Status v = []; }
class Two { Customer|Card v = Card(); }
func show(any target, string value): void {
    try {
        any r = json.parseAs("{\"v\":" + value + "}", target);
        io.println("${typeof(r.v)} ${json.stringify(r)}");
    } catch (Error e) { io.println("${e.class}: ${e.message}"); }
}
show(One, "\"a\"");
show(One, "{\"id\":\"b\"}");
show(One, "null");
show(Listed, "[\"a\",{\"id\":\"b\"}]");
show(Listed, "\"paid\"");
show(Two, "{\"id\":\"c\"}");
`
	want := `string {"v":"a"}
Customer {"v":{"id":"b"}}
null {"v":null}
list {"v":["a",{"id":"b"}]}
Status {"v":"paid"}
TypeError: deserialize Two: field "v" could be Customer or Card; define __deserialize to choose
`

	// Act
	evaluated, compiled := parityOutputs(t, source)

	// Assert
	if evaluated != want || compiled != want {
		t.Fatalf("evaluator:\n%s\nVM:\n%s\nwant:\n%s", evaluated, compiled, want)
	}
}
