package bytecode_test

import (
	"strings"
	"testing"
)

// typePositionProgram uses the types REQ and OTHER in every position a type can take, on a value of each.
const typePositionProgram = `func take(REQ r): string { return "ok"; }
func takeN(?REQ r): string { return "ok"; }
func takeU(REQ|int r): string { return "ok"; }
func takeL(list<REQ> r): string { return "ok"; }
func over(REQ r): string { return "own"; }
func over(OTHER r): string { return "other"; }
func over1(REQ r): string { return "own"; }
func over1(int r): string { return "int"; }
func ret(any r): REQ { return r; }
func retL(any r): list<REQ> { return [r]; }
class K {
    ?REQ held = null;
    list<REQ> many = [];
    static ?REQ shared = null;
    func m(REQ r): string { return "ok"; }
    func o(REQ r): string { return "own"; }
    func o(OTHER r): string { return "other"; }
    static func s(REQ r): string { return "ok"; }
}
class P { func P(REQ r) {} }
class G<T> { T v; func G(T v) { this.v = v; } }
func nested(any r): string { func h(REQ x): string { return "own"; } func h(OTHER x): string { return "other"; } return h(r); }
func nested1(any r): string { func h(REQ x): string { return "ok"; } return h(r); }
func t(string l, callable fn): void { try { io.println("${l} ${fn()}"); } catch (Error e) { io.println("${l} ${e.class}"); } }
for (v in [d.own(), d.other()]) {
    t("is", func(): any { return "${v instanceof REQ}/${v instanceof OTHER}/${[v] instanceof list<REQ>}/${v instanceof (REQ | int)}/${v instanceof ?REQ}"; });
    t("match", func(): any { return match (v) { case REQ => "RA"; case OTHER => "OA"; default => "no"; }; });
    t("var", func(): any { REQ x = v; return "ok"; });
    t("varN", func(): any { ?REQ x = v; return "ok"; });
    t("varL", func(): any { list<REQ> x = [v]; return "ok"; });
    t("varD", func(): any { dict<string, REQ> x = {"k": v}; return "ok"; });
    t("assign", func(): any { ?REQ x = null; x = v; return "ok"; });
    t("cast", func(): any { let x = v as REQ; return "ok"; });
    t("castL", func(): any { let x = [v] as list<REQ>; return "ok"; });
    t("param", func(): any { return take(v); });
    t("paramN", func(): any { return takeN(v); });
    t("paramU", func(): any { return takeU(v); });
    t("paramL", func(): any { return takeL([v]); });
    t("over", func(): any { return over(v); });
    t("over1", func(): any { return over1(v); });
    t("overcb", func(): any { return [v].map(over)[0]; });
    t("ret", func(): any { ret(v); return "ok"; });
    t("retL", func(): any { retL(v); return "ok"; });
    t("field", func(): any { let k = K(); k.held = v; return "ok"; });
    t("fieldL", func(): any { let k = K(); k.many = [v]; return "ok"; });
    t("static", func(): any { K.shared = v; return "ok"; });
    t("method", func(): any { return K().m(v); });
    t("methodO", func(): any { return K().o(v); });
    t("smethod", func(): any { return K.s(v); });
    t("ctor", func(): any { P(v); return "ok"; });
    t("generic", func(): any { let g = G<REQ>(v); return "${g instanceof G<REQ>}/${g instanceof G<OTHER>}"; });
    t("nested", func(): any { return nested(v); });
    t("nested1", func(): any { return nested1(v); });
    t("closure", func(): any { let c = func(REQ x): string { return "ok"; }; return c(v); });
}
`

const typePositionWant = `is true/false/true/true/true
match RA
var ok
varN ok
varL ok
varD ok
assign ok
cast ok
castL ok
param ok
paramN ok
paramU ok
paramL ok
over own
over1 own
overcb own
ret ok
retL ok
field ok
fieldL ok
static ok
method ok
methodO own
smethod ok
ctor ok
generic true/false
nested own
nested1 ok
closure ok
is false/true/false/false/false
match OA
var TypeError
varN TypeError
varL TypeError
varD TypeError
assign TypeError
cast TypeError
castL TypeError
param TypeError
paramN TypeError
paramU TypeError
paramL TypeError
over other
over1 RuntimeError
overcb other
ret TypeError
retL TypeError
field TypeError
fieldL TypeError
static TypeError
method TypeError
methodO other
smethod TypeError
ctor TypeError
generic TypeError
nested other
nested1 TypeError
closure TypeError
`

func TestTypeInEveryPosition_KeepsItsDeclaringModuleWhateverTheUsingFileImports(t *testing.T) {
	native := "module donor;\nimport http;\nimport web.http as wh;\nexport type RA = http.Request;\nexport type OA = wh.Request;\n" +
		"export func own(): any { return http.Request({\"path\": \"/\"}); }\nexport func other(): any { return wh.Request({\"path\": \"/\"}); }\n"
	user := "module donor;\nimport ncone;\nimport nctwo;\nexport type RA = ncone.Item;\nexport type OA = nctwo.Item;\n" +
		"export func own(): any { return ncone.Item(); }\nexport func other(): any { return nctwo.Item(); }\n"
	forms := []struct{ name, declare, req, other string }{
		{"qualified alias", "", "d.RA", "d.OA"},
		{"from-imported alias", "from donor import RA, OA;\n", "RA", "OA"},
		{"chained alias", "type LR = d.RA;\ntype LO = d.OA;\n", "LR", "LO"},
	}
	for _, kind := range []struct{ name, donor, imports string }{
		{"native types, no import", native, ""},
		{"native types, same import", native, "import http;\n"},
		{"native types, prefix names another module", native, "import web.http as http;\n"},
		{"user types, no import", user, ""},
		{"user types, same import", user, "import ncone;\n"},
		{"user types, prefix names another module", user, "import nctwo as ncone;\n"},
	} {
		for _, form := range forms {
			t.Run(kind.name+"/"+form.name, func(t *testing.T) {
				// Arrange
				modules := map[string]string{
					"donor.gb": kind.donor,
					"ncone.gb": "module ncone;\nexport class Item {}\n",
					"nctwo.gb": "module nctwo;\nexport class Item {}\n",
				}
				main := "import io;\n" + kind.imports + "import donor as d;\n" + form.declare +
					strings.NewReplacer("REQ", form.req, "OTHER", form.other).Replace(typePositionProgram)

				// Act
				ev, vm := parityModuleOutputs(t, modules, main)

				// Assert
				if ev != typePositionWant || vm != typePositionWant {
					t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, typePositionWant)
				}
			})
		}
	}
}

func TestAmbientNativeType_IsNotReadThroughAnAliasThatTakesItsModulesName(t *testing.T) {
	// Arrange
	program := "import io;\nimport http as nh;\nimport web.http as http;\n" +
		"let own = nh.Request({\"path\": \"/\"}) as any;\nlet other = http.Request({\"path\": \"/\"}) as any;\n" +
		"func over(Request r): string { return \"native\"; }\nfunc over(http.Request r): string { return \"web\"; }\n" +
		"io.println(\"${own instanceof Request}/${other instanceof Request}/${own instanceof http.Request}/${other instanceof http.Request}\");\n" +
		"io.println(\"${over(own)} ${over(other)}\");\n" +
		"try { list<Request> l = [other]; io.println(\"accepted\"); } catch (TypeError e) { io.println(\"rejected\"); }\n"
	want := "true/false/false/true\nnative web\nrejected\n"

	// Act
	ev, vm := parityOutputsStdlib(t, program)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestInheritedMember_ReadsItsTypesInItsOwnModule(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"ncone.gb": "module ncone;\nexport class Item {}\n",
		"nctwo.gb": "module nctwo;\nexport class Item {}\n",
		"basem.gb": "module basem;\nimport ncone as nctwo;\nimport nctwo as ncone;\n" +
			"export class Base {\n    ?nctwo.Item held = null;\n    static ?nctwo.Item shared = null;\n" +
			"    func take(nctwo.Item i): string { return \"one\"; }\n    func take(ncone.Item i): string { return \"two\"; }\n" +
			"    func give(any v): nctwo.Item { return v; }\n}\n",
	}
	main := "import io;\nimport basem;\nimport ncone;\nimport nctwo;\n" +
		"class Child extends basem.Base { func take(string s): string { return s; } }\n" +
		"func t(callable f): void { try { io.println(f()); } catch (Error e) { io.println(e.class); } }\n" +
		"for (v in [ncone.Item() as any, nctwo.Item()]) {\n" +
		"    t(func(): any { return Child().take(v); });\n" +
		"    t(func(): any { let c = Child(); c.held = v; return \"held\"; });\n" +
		"    t(func(): any { Child.shared = v; return \"shared\"; });\n" +
		"    t(func(): any { Child().give(v); return \"given\"; });\n}\n"
	want := "one\nheld\nshared\ngiven\ntwo\nTypeError\nTypeError\nTypeError\n"

	// Act
	ev, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestCallbackSignature_ComparesTypesByDeclaringModule(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"donor.gb": "module donor;\nimport http;\nexport func own(): http.Request { return http.Request({\"path\": \"/\"}); }\n" +
			"export func run(func(http.Request): string cb): string { return cb(own()); }\n",
	}
	main := "import io;\nimport http as nh;\nimport web.http as http;\nimport donor as d;\n" +
		"io.println(d.run(func(nh.Request r): string { return \"native\"; }));\n" +
		"let wrong = func(http.Request r): string { return \"web\"; } as any;\n" +
		"try { io.println(d.run(wrong)); } catch (TypeError e) { io.println(e.message); }\n"
	want := "native\nrun expects func(http.Request): string for parameter 'cb', got func(web.http.Request): string\n"

	// Act
	ev, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestExportedAliasOfABareNativeType_IsNotReadAsTheUsingFilesOwnClass(t *testing.T) {
	const donor = `module donor;
import http;
export type A = Request;
export type L = list<Request>;
export type U = Request | int;
export func mk(): any { return http.Request({"path": "/"}); }
export func take(Request r): string { return "ok"; }
`
	const program = `import io;
import donor as d;
type LA = d.A;
func t(string l, callable f): void { try { io.println("${l} ${f()}"); } catch (Error e) { io.println("${l} ${e.class}"); } }
func p(d.A r): string { return "native"; }
func o(d.A r): string { return "native"; }
func o(Request r): string { return "mine"; }
class C { ?d.A f = null; static ?LA s = null; }
for (v in [d.mk(), Request() as any]) {
  t("is", func(): any { return "${v instanceof d.A}/${v instanceof LA}/${v instanceof Request}/${[v] instanceof d.L}/${v instanceof d.U}"; });
  t("p", func(): any { return p(v); });
  t("o", func(): any { return o(v); });
  t("take", func(): any { return d.take(v); });
  t("var", func(): any { d.A x = v; return "ok"; });
  t("cast", func(): any { let x = v as d.A; return "ok"; });
  t("list", func(): any { d.L x = [v]; return "ok"; });
  t("f", func(): any { C().f = v; return "ok"; });
  t("s", func(): any { C.s = v; return "ok"; });
  t("m", func(): any { return match (v) { case d.A => "A"; case Request => "mine"; default => "no"; }; });
}
`
	const want = `is true/true/false/true/true
p native
o native
take ok
var ok
cast ok
list ok
f ok
s ok
m A
is false/false/true/false/false
p TypeError
o mine
take TypeError
var TypeError
cast TypeError
list TypeError
f TypeError
s TypeError
m mine
`
	for _, tc := range []struct{ name, own string }{
		{"declared class", "class Request { func Request() {} }\n"},
		{"from-imported class", "from mine import Request;\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			modules := map[string]string{"donor.gb": donor, "mine.gb": "module mine;\nexport class Request { func Request() {} }\n"}

			// Act
			ev, vm := parityModuleOutputs(t, modules, strings.Replace(program, "type LA", tc.own+"type LA", 1))

			// Assert
			if ev != want || vm != want {
				t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
			}
		})
	}
}

func TestTypeArgument_NamesTheCallersClassInsideAModuleWithTheSameClassName(t *testing.T) {
	// Arrange
	modules := map[string]string{"lib.gb": `module lib;
export class Item { func Item() {} func n(): string { return "lib"; } }
export func conv<K>(any x): K { return x as K; }
export func convList<K>(any x): any { return [x] as list<K>; }
export func isa<K>(any x): bool { return x instanceof K; }
export func lst<K>(any x): list<K> { list<K> l = [x]; return l; }
export func m<K>(any x): string { return match (x) { case K => "K"; case Item => "lib"; default => "no"; }; }
export func nest<K>(any x): string { func h(K y): string { return "K"; } func h(Item y): string { return "lib"; } return h(x); }
export class Box<K> { ?K v = null; func set(any v): void { this.v = v; } func isit(any x): bool { return x instanceof K; } func isl(any x): bool { return x instanceof list<K>; } }
export func own(): any { return Item(); }
`}
	main := `import io;
import lib;
class Item { func Item() {} func n(): string { return "main"; } }
func t(string l, callable f): void { try { io.println("${l} ${f()}"); } catch (Error e) { io.println("${l} ${e.class}"); } }
for (v in [Item() as any, lib.own()]) {
  t("conv", func(): any { return lib.conv<Item>(v).n(); });
  t("convL", func(): any { return lib.conv<lib.Item>(v).n(); });
  t("isa", func(): any { return "${lib.isa<Item>(v)}/${lib.isa<lib.Item>(v)}/${lib.isa<list<Item>>([v])}/${lib.isa<?Item>(v)}"; });
  t("convList", func(): any { return lib.convList<Item>(v).length; });
  t("lst", func(): any { return lib.lst<Item>(v).length; });
  t("m", func(): any { return lib.m<Item>(v); });
  t("nest", func(): any { return lib.nest<Item>(v); });
  t("box", func(): any { let b = lib.Box<Item>(); return "${b.isit(v)}/${b.isl([v])}"; });
  t("boxset", func(): any { let b = lib.Box<Item>(); b.set(v); return "ok"; });
  t("boxis", func(): any { let b = lib.Box<Item>(); return "${b instanceof lib.Box<Item>}/${b instanceof lib.Box<lib.Item>}"; });
}
`
	want := `conv main
convL TypeError
isa true/false/true/true
convList 1
lst 1
m K
nest K
box true/true
boxset ok
boxis true/false
conv TypeError
convL lib
isa false/true/false/false
convList TypeError
lst TypeError
m lib
nest lib
box false/false
boxset TypeError
boxis true/false
`

	// Act
	ev, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
