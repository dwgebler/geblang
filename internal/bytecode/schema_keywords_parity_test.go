package bytecode_test

import (
	"path/filepath"
	"testing"
)

func TestParitySchemaBoundKeywords(t *testing.T) {
	stdlib, err := filepath.Abs("../../stdlib")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, stdlib, `import io;
import schema;
import schema.validator as sv;
let rules = {
    "type": "object",
    "properties": {
        "age": {"type": "number", "minimum": 0, "maximum": 150},
        "name": {"type": "string", "minLength": 1, "maxLength": 3, "nullable": true},
        "tags": {"type": "array", "minItems": 1, "maxItems": 2},
    },
};
io.println(schema.validate({"age": -1, "name": "abcd", "tags": []}, rules)["errors"]);
io.println(schema.validate({"age": 2.5, "name": null, "tags": [1]}, rules)["valid"]);
class Checker { func check(any v): list<string> { return sv.of(rules).errors(v); } }
io.println(Checker().check({"age": 500}));
`)
	want := `["$.age: -1 is below minimum 0", "$.name: length 4 is above maxLength 3", "$.tags: item count 0 is below minItems 1"]
true
["$.age: 500 is above maximum 150"]
`
	if ev != want || vm != want {
		t.Fatalf("schema keyword parity:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
