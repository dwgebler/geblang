package bytecode_test

import "testing"

func TestResolveClass_ReadsANameAsTheDeclaringFileWritesIt(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"donor.gb": `module donor;
import http;
export type Native = http.Request;
export class Item {}
export enum Level { Low }
`,
		"deep.gb": `module deep;
export class Item {}
export class Only {}
export enum Level { Low }
`,
		"other.gb": `module other;
import deep as donor;
import web.http as http;
export class Scope {}
export func make(): list<any> { return [donor.Item, http.Request, donor.Level]; }
`,
		"user.gb": "module user;\nimport donor;\nexport func make(): any { return donor.Item(); }\n",
	}
	main := `import deep as donor;
import io;
import other;
import reflect;
import user;
import web.http as http;
class Local {}
func take(donor.Item a, http.Request b): http.Request { return b; }
let theirs = other.make();
io.println(reflect.resolveClass(Local, "donor.Item") == donor.Item);
io.println(reflect.resolveClass(take, "http.Request") == http.Request);
io.println(reflect.resolveClass(Local, "donor.Only") == donor.Only);
io.println(reflect.resolveClass(Local, "deep.Item") == donor.Item);
io.println(reflect.resolveEnum(Local, "donor.Level") == donor.Level);
io.println(reflect.resolveClass(other.Scope, "donor.Item") == theirs[0]);
io.println(reflect.resolveClass(other.Scope, "http.Request") == theirs[1]);
io.println(reflect.resolveEnum(other.Scope, "donor.Level") == theirs[2]);
let parameters = reflect.parameters(take) as list<dict<string, any>>;
io.println(parameters[0]["class"] == donor.Item);
io.println(parameters[1]["class"] == http.Request);
io.println(reflect.returnClass(take)["class"] == http.Request);
`
	want := "true\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\n"

	// Act
	ev, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
