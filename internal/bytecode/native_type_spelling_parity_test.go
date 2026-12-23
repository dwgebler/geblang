package bytecode_test

import (
	"fmt"
	"strings"
	"testing"
)

type nativeSpelling struct{ imports, name string }

func spellingsOf(module, name string) map[string]nativeSpelling {
	return map[string]nativeSpelling{
		"bare":      {"", name},
		"qualified": {"import " + module + ";", module + "." + name},
		"aliased":   {"import " + module + " as h;", "h." + name},
		"imported":  {"from " + module + " import " + name + ";", name},
		"renamed":   {"from " + module + " import " + name + " as Rn;", "Rn"},
	}
}

func TestNativeTypeSpelling_EverySpellingIsTheSameType(t *testing.T) {
	const program = `import io;
import %[3]s as other;
%[1]s
type Local = %[2]s;
class Holder { ?%[2]s one = null; list<%[2]s> many = []; }
class Box<T> { T v; func Box(T v) { this.v = v; } }
interface Maker { func make(%[2]s x): %[2]s; }
class Impl implements Maker { func make(other.%[4]s x): other.%[4]s { return x; } }
class Base { func wrap(other.%[4]s x): list<other.%[4]s> { return [x]; } }
class Sub extends Base { @override func wrap(%[2]s x): list<%[2]s> { return [x]; } }
func pick(%[2]s x): string { return "native"; }
func pick(int x): string { return "int"; }
func pickList(list<%[2]s> x): string { return "native list"; }
func pickList(list<int> x): string { return "int list"; }
func first<T>(list<T> xs): T { return xs[0]; }
other.%[4]s base = %[5]s;
any opaque = base;
%[2]s v = base;
other.%[4]s back = v;
?%[2]s maybe = v;
?other.%[4]s maybeBack = maybe;
%[2]s|int either = base;
any eitherValue = either;
io.println("${opaque instanceof %[2]s} ${(1 as any) instanceof %[2]s} ${(opaque as %[2]s) instanceof other.%[4]s} ${eitherValue instanceof (%[2]s|int)}");
list<%[2]s> l = [base];
list<other.%[4]s> l2 = l;
list<%[2]s> l3 = l2;
list<Local> l4 = l2;
any la = l;
any lb = l2;
io.println("${la instanceof list<other.%[4]s>} ${lb instanceof list<%[2]s>} ${l4.length()}");
dict<string, %[2]s> d = {"a": base};
dict<string, other.%[4]s> d2 = d;
list<list<%[2]s>> nested = [[base]];
list<list<other.%[4]s>> nested2 = nested;
io.println("${d2.length()} ${nested2.length()}");
Holder holder = Holder();
holder.one = base;
holder.many = l2;
list<other.%[4]s> many = holder.many;
Box<%[2]s> box = Box<other.%[4]s>(base);
Box<other.%[4]s> box2 = Box<%[2]s>(base);
any boxed = box2;
io.println("${many.length()} ${boxed instanceof Box<%[2]s>}");
Impl().make(base);
list<other.%[4]s> wrapped = Sub().wrap(base);
func(other.%[4]s): string f = func(%[2]s x): string { return "called"; };
other.%[4]s got = first(l);
io.println("${wrapped.length()} ${f(base)} ${pick(base)} ${pickList(l2)}");
let named = match (opaque) { case %[2]s m => "matched"; default => "missed"; };
io.println(named);
try { l.push(1 as any); } catch (TypeError e) { io.println("rejected"); }
`
	const want = "true false true true\ntrue true 1\n1 1\n1 true\n1 called native native list\nmatched\nrejected\n"
	for _, typ := range []struct{ module, name, value string }{
		{"http", "Response", `other.Response("x", 200)`},
		{"http", "Headers", `other.Headers({"a": "b"})`},
		{"http", "Cookie", `other.Cookie("a=b")`},
		{"re", "RegexSet", `other.set(["a"])`},
	} {
		for name, spelling := range spellingsOf(typ.module, typ.name) {
			t.Run(typ.name+"/"+name, func(t *testing.T) {
				source := fmt.Sprintf(program, spelling.imports, spelling.name, typ.module, typ.name, typ.value)

				evaluated, compiled := parityOutputsStdlib(t, source)

				if evaluated != want || compiled != want {
					t.Fatalf("evaluator %q, vm %q, want %q", evaluated, compiled, want)
				}
			})
		}
	}
}

func TestNativeTypeSpelling_InterfacesMatchInCollections(t *testing.T) {
	for name, spelling := range spellingsOf("log", "LogInterface") {
		t.Run(name, func(t *testing.T) {
			source := fmt.Sprintf(`import io;
import log as other;
%[1]s
class Sink implements other.LogInterface { func handle(any a, any b, any c): void {} }
list<%[2]s> l = [Sink()];
list<other.LogInterface> l2 = l;
any v = l2;
io.println("${v instanceof list<%[2]s>} ${Sink() instanceof other.LogInterface}");
`, spelling.imports, spelling.name)

			evaluated, compiled := parityOutputsStdlib(t, source)

			if evaluated != "true true\n" || compiled != evaluated {
				t.Fatalf("evaluator %q, vm %q", evaluated, compiled)
			}
		})
	}
}

func TestNativeTypeSpelling_ReflectionReturnsTheClass(t *testing.T) {
	for name, spelling := range spellingsOf("http", "Response") {
		t.Run(name, func(t *testing.T) {
			source := fmt.Sprintf("import io;\nimport reflect;\n%s\nfunc f(%[2]s x, list<%[2]s> y): %[2]s { return x; }\nlet p = reflect.parameters(f);\nio.println(\"${p[0][\"class\"]} ${p[1][\"elementClass\"]} ${reflect.returnClass(f)[\"class\"]}\");\n", spelling.imports, spelling.name)

			evaluated, compiled := parityOutputsStdlib(t, source)

			if strings.Count(evaluated, "<class Response>") != 3 || compiled != evaluated {
				t.Fatalf("evaluator %q, vm %q", evaluated, compiled)
			}
		})
	}
}

func TestNativeTypeSpelling_AProgramsOwnMeaningWins(t *testing.T) {
	for name, tc := range map[string]struct{ source, want string }{
		"class":             {"import io;\nimport http as h;\nclass Response { int n = 5; }\nlist<Response> l = [Response()];\nany a = l;\nany r = h.Response(\"x\", 200);\nio.println(\"${a instanceof list<Response>} ${a instanceof list<h.Response>} ${r instanceof Response}\");\n", "true false false\n"},
		"alias":             {"import io;\ntype Response = int;\nlist<Response> l = [1];\nio.println(l[0]);\n", "1\n"},
		"type parameter":    {"import io;\nclass H<Request, Response> { func run(func(Request): Response f, Request r): Response { return f(r); } }\nio.println(H<int, string>().run(func(int x): string { return \"v${x}\"; }, 4));\n", "v4\n"},
		"several owners":    {"import io;\nimport re;\nimport pcre;\nfrom re import Pattern as P;\nany p = pcre.compile(\"a\");\nlist<P> l = [re.compile(\"b\")];\nlist<re.Pattern> q = l;\nio.println(\"${p instanceof P} ${p instanceof pcre.Pattern} ${q.length()}\");\n", "false true 1\n"},
		"imported subclass": {"import io;\nimport http;\nfrom http import Response as R;\nclass Mine extends R { func Mine() { parent(\"x\", 201); } }\nMine m = Mine();\nhttp.Response b = m;\nlist<http.Response> l = [m];\nlist<R> l2 = l;\nio.println(\"${b.status} ${m instanceof R} ${l2.length()}\");\n", "201 true 1\n"},
	} {
		t.Run(name, func(t *testing.T) {
			evaluated, compiled := parityOutputsStdlib(t, tc.source)

			if evaluated != tc.want || compiled != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", evaluated, compiled, tc.want)
			}
		})
	}
}
