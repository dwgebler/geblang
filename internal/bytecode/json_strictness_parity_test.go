package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const jsonStrictnessShow = `func show(string label, callable f): void {
    try {
        io.println("${label}: ${f()}");
    } catch (Error e) {
        io.println("${label}: ${typeof(e)} ${e.message}");
    }
}
`

func TestJSONDuplicateKeysRejectedOnBothBackends(t *testing.T) {
	source := `import io;
import json;
` + jsonStrictnessShow + `
show("parse", func(): any { return json.parse("{\"a\": 1, \"a\": 2}"); });
show("allow", func(): any { return json.parse("{\"a\": 1, \"a\": 2}", {"allowDuplicateKeys": true}); });
show("off", func(): any { return json.parse("{\"a\": 1, \"a\": 2}", {"allowDuplicateKeys": false}); });
show("nested", func(): any { return json.parse("{\"o\": {\"b\": 1, \"b\": 2}}"); });
show("siblings", func(): any { return json.parse("{\"a\": {\"a\": 1}, \"b\": [{\"a\": 1}, {\"a\": 2}]}"); });
show("wide", func(): any { return json.parse("{\"a\":1,\"b\":2,\"c\":3,\"d\":4,\"e\":5,\"f\":6,\"g\":7,\"h\":8,\"i\":9,\"j\":10,\"c\":11}"); });
show("ninth", func(): any { return json.parse("{\"a\":1,\"b\":2,\"c\":3,\"d\":4,\"e\":5,\"f\":6,\"g\":7,\"h\":8,\"a\":9}"); });
show("escaped", func(): any { return json.parse("{\"a\": 1, \"\\u0061\": 2}"); });
show("validate", func(): any { return json.validate("{\"a\": 1, \"a\": 2}"); });
show("validateAllow", func(): any { return json.validate("{\"a\": 1, \"a\": 2}", {"allowDuplicateKeys": true}); });
show("detailed", func(): any { return json.validateDetailed("{\n  \"a\": 1,\n  \"a\": 2\n}"); });
show("try", func(): any { return json.tryParse("{\"a\": 1, \"a\": 2}"); });
show("tryAllow", func(): any { return json.tryParse("{\"a\": 1, \"a\": 2}", {"allowDuplicateKeys": true}); });
show("unknown", func(): any { return json.parse("{}", {"strict": true}); });
show("badType", func(): any { return json.parse("{}", {"allowDuplicateKeys": "yes"}); });
`
	ev, vm := parityOutputs(t, source)
	want := `parse: RuntimeError duplicate object key "a"
allow: {"a": 2}
off: RuntimeError duplicate object key "a"
nested: RuntimeError duplicate object key "b"
siblings: {"a": {"a": 1}, "b": [{"a": 1}, {"a": 2}]}
wide: RuntimeError duplicate object key "c"
ninth: RuntimeError duplicate object key "a"
escaped: RuntimeError duplicate object key "a"
validate: false
validateAllow: true
detailed: {"error": {"column": 3, "line": 3, "message": "duplicate object key \"a\"", "offset": 15}, "valid": false}
try: {"error": {"column": 10, "line": 1, "message": "duplicate object key \"a\"", "offset": 10}, "ok": false, "value": null}
tryAllow: {"error": null, "ok": true, "value": {"a": 2}}
unknown: RuntimeError json.parse options: unknown key "strict"
badType: RuntimeError json.parse options.allowDuplicateKeys must be bool
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestJSONParseAsRequiredFieldsOnBothBackends(t *testing.T) {
	source := `import io;
import json;
` + jsonStrictnessShow + `
class Address { string city; ?string zip; }
class Base { string id; }
class User extends Base {
    string name;
    int age = 3;
    ?string nick;
    Address home;
    list<Address> others = [];
    dict<string, Address> byName = {};
}
class Box<T> { T item; }
class Loose { any x; }
func decode<T>(string body): T { return json.parseAs(body, T); }

show("own", func(): any { return json.parseAs("{\"id\": \"1\", \"home\": {\"city\": \"x\"}}", User); });
show("inherited", func(): any { return json.parseAs("{\"name\": \"n\", \"home\": {\"city\": \"x\"}}", User); });
show("nested", func(): any { return json.parseAs("{\"id\": \"1\", \"name\": \"n\", \"home\": {}}", User); });
show("list", func(): any { return json.parseAs("{\"id\": \"1\", \"name\": \"n\", \"home\": {\"city\": \"x\"}, \"others\": [{\"city\": \"a\"}, {\"zip\": \"z\"}]}", User); });
show("dict", func(): any { return json.parseAs("{\"id\": \"1\", \"name\": \"n\", \"home\": {\"city\": \"x\"}, \"byName\": {\"k\": {}}}", User); });
show("ok", func(): any {
    User u = json.parseAs("{\"id\": \"1\", \"name\": \"n\", \"home\": {\"city\": \"x\"}}", User);
    return "${u.id} ${u.name} ${u.age} ${u.nick} ${u.home.city} ${u.home.zip}";
});
show("dup", func(): any { return json.parseAs("{\"id\": \"1\", \"id\": \"2\"}", User); });
show("dupAllow", func(): any {
    User u = json.parseAs("{\"id\": \"1\", \"id\": \"2\", \"name\": \"n\", \"home\": {\"city\": \"x\"}}", User, {"allowDuplicateKeys": true});
    return u.id;
});
show("boundRequired", func(): any { return decode<Box<string>>("{}"); });
show("boundNullable", func(): any { return decode<Box<?string>>("{}").item; });
show("unbound", func(): any { return json.parseAs("{}", Box).item; });
show("any", func(): any { return json.parseAs("{}", Loose).x; });
`
	ev, vm := parityOutputs(t, source)
	want := `own: MissingFieldError User.name is required
inherited: MissingFieldError User.id is required
nested: MissingFieldError Address.city is required (at home.city)
list: MissingFieldError Address.city is required (at others[1].city)
dict: MissingFieldError Address.city is required (at byName.k.city)
ok: 1 n 3 null x null
dup: RuntimeError duplicate object key "id"
dupAllow: 2
boundRequired: MissingFieldError Box.item is required
boundNullable: null
unbound: null
any: null
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestJSONParseAsRequiredFieldsCrossModule(t *testing.T) {
	dir := t.TempDir()
	module := `module jsonreqmodels;
export class Place { string city; ?string zip; }
export class Account {
    string id;
    int level = 1;
    Place place;
}
`
	if err := os.WriteFile(filepath.Join(dir, "jsonreqmodels.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import json;
from jsonreqmodels import Account, Place;
` + jsonStrictnessShow + `
class Member extends Account { string handle; }

show("imported", func(): any { return json.parseAs("{\"place\": {\"city\": \"c\"}}", Account); });
show("importedNested", func(): any { return json.parseAs("{\"id\": \"a\", \"place\": {}}", Account); });
show("subclassOwn", func(): any { return json.parseAs("{\"id\": \"a\", \"place\": {\"city\": \"c\"}}", Member); });
show("subclassInherited", func(): any { return json.parseAs("{\"handle\": \"h\", \"place\": {\"city\": \"c\"}}", Member); });
show("ok", func(): any {
    Member m = json.parseAs("{\"id\": \"a\", \"handle\": \"h\", \"place\": {\"city\": \"c\"}}", Member);
    return "${m.id} ${m.handle} ${m.level} ${m.place.city}";
});
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := `imported: MissingFieldError Account.id is required
importedNested: MissingFieldError Place.city is required (at place.city)
subclassOwn: MissingFieldError Member.handle is required
subclassInherited: MissingFieldError Member.id is required
ok: a h 1 c
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestJSONNumberGrammarAndOptionKeysOnBothBackends(t *testing.T) {
	source := `import io;
import json;
import dataframe;
` + jsonStrictnessShow + `
for (s in ["01", "-01", "[00]", "{\"a\": 007}", "1.", "-", "1e", "0", "-0", "0.5", "0e1"]) {
    let r = json.tryParse(s);
    string message = r["error"] == null ? "" : r["error"]["message"];
    io.println("${s} ${json.validate(s)} ${r["ok"]} ${r["value"]} [${message}]");
}
show("parse", func(): any { return json.parse("01"); });
show("stringifyUnknown", func(): any { return json.stringify({"a": 1}, {"pretty": true}); });
show("stringifyKnown", func(): any { return json.stringify({"b": 1, "a": 2}, {"sortKeys": true, "indent": 0}); });
show("frameDup", func(): any { return dataframe.fromJson("[{\"a\": 1, \"a\": 2}]"); });
show("frameOk", func(): any { return dataframe.fromJson("[{\"a\": 1}, {\"a\": 2}]").rows(); });
`
	ev, vm := parityOutputs(t, source)
	want := `01 false false null [invalid number literal "01": leading zero]
-01 false false null [invalid number literal "-01": leading zero]
[00] false false null [invalid number literal "00": leading zero]
{"a": 007} false false null [invalid number literal "007": leading zero]
1. false false null [invalid number literal "1."]
- false false null [invalid number literal "-"]
1e false false null [invalid number literal "1e"]
0 true true 0 []
-0 true true 0 []
0.5 true true 0.5 []
0e1 true true 0.0 []
parse: RuntimeError invalid number literal "01": leading zero
stringifyUnknown: RuntimeError json.stringify options: unknown key "pretty"
stringifyKnown: {"a":2,"b":1}
frameDup: RuntimeError json records parse: duplicate object key "a"
frameOk: 2
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestJSONMissingFieldErrorIsStructuredOnBothBackends(t *testing.T) {
	source := `import io;
import json;
` + jsonStrictnessShow + `
class Address { string city; ?string zip; }
class User { string name; string email; Address home; list<Address> stops = []; }

try {
    json.parseAs("{\"home\": {}, \"stops\": [{\"zip\": \"z\"}]}", User);
} catch (MissingFieldError e) {
    io.println("${typeof(e)} ${e instanceof ValueError} ${e.fields}");
    io.println(e.message);
}
func nested(): void { json.parseAs("{\"name\": \"n\", \"email\": \"e\", \"home\": {}}", User); }
try {
    nested();
} catch (ValueError e) {
    io.println("${e instanceof MissingFieldError} ${e.fields}");
}
show("lenient", func(): any {
    User u = json.parseAs("{\"home\": {}}", User, {"allowMissingFields": true});
    return "${u.name} ${u.home.city}";
});
show("lenientBadType", func(): any { return json.parseAs("{}", User, {"allowMissingFields": 1}); });
show("parseRejects", func(): any { return json.parse("{}", {"allowMissingFields": true}); });
`
	ev, vm := parityOutputs(t, source)
	want := `MissingFieldError true ["name", "email", "home.city", "stops[0].city"]
User.name is required; User.email is required; Address.city is required (at home.city); Address.city is required (at stops[0].city)
true ["home.city"]
lenient: null null
lenientBadType: RuntimeError json.parseAs options.allowMissingFields must be bool
parseRejects: RuntimeError json.parse options: unknown key "allowMissingFields"
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
