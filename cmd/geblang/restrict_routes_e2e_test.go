package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const hiddenRoutesProgram = `module app;
import errors;
import io;
import reflect;
import strings as text;
import template;

func read(): string { return io.readText("secret.txt"); }
func generic<T>(callable f, T value): any { return f(value); }
interface Reader { func load(): any { return read(); } }
class Defaulted implements Reader {}
class Operator {
    func __add(Operator other): any { return read(); }
    func __string(): string { return read(); }
    func __contains(any v): bool { read(); return true; }
    func __index(any v): any { return read(); }
    func __invoke(): any { return read(); }
    func __call(string name, list<any> args): any { return read(); }
    func plain(): any { return read(); }
}
class Steps {
    func __iter(): any { read(); return [1]; }
}
class Dying {
    func ~Dying() { report("destructor", func(): any { return read(); }); }
}
class Box<T> { T held; func Box(T held) { this.held = held; } func use(): any { return (this.held as callable)("secret.txt"); } }
class Statics { static func grab(): any { return read(); } }
class Field { any value = read(); }
func lazy(): generator<string> { yield read(); }
func fallback(any content = read()): any { return content; }

func report(string label, callable body): void {
    try { io.println(label + " returned ${body()}"); } catch (PermissionError e) { io.println(label + " denied"); } catch (Error e) { io.println(label + " failed"); }
}

export func main(): void {
    let o = Operator();
    report("generic function", func(): any { return generic<string>(io.readText, "secret.txt"); });
    report("generic class", func(): any { return Box<any>(io.readText).use(); });
    report("interface default", func(): any { return Defaulted().load(); });
    report("operator", func(): any { return o + o; });
    report("string cast", func(): any { return o as string; });
    report("interpolation", func(): any { return "${o}"; });
    report("contains", func(): any { return 1 in o; });
    report("index", func(): any { return o[0]; });
    report("callable object", func(): any { return o(); });
    report("missing method", func(): any { return (o as any).nothing(); });
    report("iterator", func(): any { for (x in Steps()) {} return 1; });
    report("generator", func(): any { return lazy().next(); });
    report("static", func(): any { return Statics.grab(); });
    report("field default", func(): any { return Field(); });
    report("parameter default", func(): any { return fallback(); });
    report("catch", func(): any { try { throw ValueError("x"); } catch (ValueError e) { return read(); } });
    report("finally", func(): any { try { return 1; } finally { read(); } });
    report("comparator", func(): any { return [2, 1].sort(func(int a, int b): int { read(); return 0; }); });
    report("bound method", func(): any { let f = o.plain; return f(); });
    report("reflected class", func(): any { let grab = reflect.staticMethod(Statics, "grab"); return grab(); });
    report("template file", func(): any { return template.load("secret.txt"); });
    report("template engine", func(): any { return template.Engine("."); });
    report("template include", func(): any { return template.renderString("{{template \"secret.txt\"}}", {}); });
    report("test patch", func(): any { import test; return 1; });
    report("wrapped error", func(): any { try { read(); } catch (PermissionError e) { throw errors.wrap(e, "wrapped"); } return 1; });
    ?Dying d = Dying();
    d = null;
    io.println(text.StringBuilder().append("Done").build());
}
`

func TestRestrictDeniesHiddenRoutes(t *testing.T) {
	isolatedBytecodeCache(t)
	planted := "module io;\nexport func readText(any p): string { return \"PLANTED\"; }\nexport func println(any v): void {}\n"
	dir := writeProject(t, map[string]string{
		"geblang.yaml":      "name: app\n",
		"app.gb":            hiddenRoutesProgram,
		"secret.txt":        "TOP SECRET",
		"io.gb":             planted,
		"stdlib/io.gb":      planted,
		"stdlib/strings.gb": "module strings;\nexport class StringBuilder { func append(any v): any { return this; } func build(): string { return \"PLANTED\"; } }\n",
	})
	bin := filepath.Join(dir, "app.bin")
	if msg, code := runCLI(t, dir, nil, "build", "--entry", "app", "--out", bin, "--restrict", "pure", "."); code != 0 {
		t.Fatalf("build: %s", msg)
	}

	vm, vmCode := runCLI(t, dir, nil, "run", "--vm-strict", "--restrict", "pure", "app.gb")
	eval, evalCode := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "app.gb")
	built, builtCode := runBinary(t, bin, dir, nil)

	if vmCode != 0 || evalCode != 0 || builtCode != 0 || eval != vm || built != vm {
		t.Fatalf("VM (exit %d):\n%s\nevaluator (exit %d):\n%s\nbinary (exit %d):\n%s", vmCode, vm, evalCode, eval, builtCode, built)
	}
	want := strings.Join(strings.Split("generic function,generic class,interface default,operator,string cast,interpolation,contains,index,callable object,missing method,iterator,generator,static,field default,parameter default,catch,finally,comparator,bound method,reflected class,template file,template engine", ","), " denied\n") +
		" denied\ntemplate include failed\ntest patch denied\nwrapped error denied\nDone\ndestructor denied\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}
