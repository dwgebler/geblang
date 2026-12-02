package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityInheritedOverloadsSameModule(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;

class Formatter {
    func format(string s): string { return "str:" + s; }
    func format(int n): string { return "int:${n}"; }
    func label(string s, int width = 0): string { return "label:${s}:${width}"; }
    static func make(string s): string { return "smake:" + s; }
    static func make(int n): string { return "imake:${n}"; }
}

class Loud extends Formatter {
    func format(string s): string { return "LOUD:" + s; }
    func viaParent(int n): string { return parent.format(n); }
    func viaThis(int n): string { return this.format(n); }
    static func make(bool b): string { return "bmake:${b}"; }
}

class Quiet extends Loud {
    func format(bool b): string { return "bool:${b}"; }
}

class AnyFormatter extends Formatter {
    func format(any value): string { return "any:${value}"; }
}

class Box<T> {
    func put(T value): string { return "box:${value}"; }
    func put(T value, int times): string { return "box:${value}x${times}"; }
}

class StringBox extends Box<string> {
    func put(string value): string { return "stringbox:" + value; }
}

func wrap(any target): any {
    return func(any ...args): any { return "w(" + target(...args) + ")"; };
}

class Wrapped extends Formatter {
    @wrap
    func format(string s): string { return "wrapped:" + s; }
}

func show(Formatter f, any value): string { return f.format(value); }

Loud loud = Loud();
io.println(loud.format(1));
io.println(loud.format("a"));
io.println(show(Loud(), 2));
io.println(show(Loud(), "b"));
any untyped = Quiet();
io.println(untyped.format(3));
io.println(untyped.format(true));
io.println(untyped.format("c"));
io.println(loud.viaParent(4));
io.println(loud.viaThis(5));
io.println(Loud.make("s"));
io.println(Loud.make(6));
io.println(Loud.make(false));
io.println(AnyFormatter().format("x"));
io.println(AnyFormatter().format(7));
io.println(loud.label(s: "n", width: 2));
let positional = ["p", 3];
io.println(loud.label(...positional));
io.println(StringBox().put("g"));
io.println(StringBox().put("g", 2));
io.println(Wrapped().format("z"));
io.println(Wrapped().format(8));
let value = loud.format;
io.println(value("v"));
let reflected = reflect.method(loud, "format");
io.println(reflected(9));
io.println(reflected("r"));
try {
    untyped.format([1]);
} catch (Error e) {
    io.println(e.message);
}
`)
	want := "int:1\nLOUD:a\nint:2\nLOUD:b\nint:3\nbool:true\nLOUD:c\nint:4\nint:5\nsmake:s\nimake:6\nbmake:false\nany:x\nany:7\nlabel:n:2\nlabel:p:3\nstringbox:g\nbox:gx2\nw(wrapped:z)\nint:8\nLOUD:v\nint:9\nLOUD:r\nno matching overload for Quiet.format\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityInheritedOverloadsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	modules := map[string]string{
		"io_base.gb": `module io_base;

export class Formatter {
    func format(string s): string { return "str:" + s; }
    func format(int n): string { return "int:${n}"; }
    static func make(string s): string { return "smake:" + s; }
    static func make(int n): string { return "imake:${n}"; }
}
`,
		"io_mid.gb": `module io_mid;

import io_base;

export class Mid extends io_base.Formatter {
    func format(bool b): string { return "bool:${b}"; }
}

export class Remote extends Mid {
    func format(string s): string { return "remote:" + s; }
}
`,
	}
	for name, source := range modules {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import reflect;
import io_base;
import io_mid;

class Loud extends io_base.Formatter {
    func format(string s): string { return "LOUD:" + s; }
    func viaParent(int n): string { return parent.format(n); }
    static func make(bool b): string { return "bmake:${b}"; }
}

class Deep extends io_mid.Mid {
    func format(string s): string { return "DEEP:" + s; }
}

class Deeper extends Deep {
    func format(float f): string { return "float:${f}"; }
}

class AnyLoud extends io_base.Formatter {
    func format(any value): string { return "any:${value}"; }
}

func show(io_base.Formatter f, any value): string { return f.format(value); }

Loud loud = Loud();
io.println(loud.format(1));
io.println(loud.format("a"));
io.println(show(Loud(), 2));
io.println(loud.viaParent(3));
Deeper deeper = Deeper();
io.println(deeper.format(4));
io.println(deeper.format("b"));
io.println(deeper.format(true));
io.println(deeper.format(1.5f));
any untyped = Deeper();
io.println(untyped.format(5));
io.println(untyped.format(n: 6));
let args = [7];
io.println(untyped.format(...args));
io_mid.Remote remote = io_mid.Remote();
io.println(remote.format(8));
io.println(remote.format("c"));
io.println(show(io_mid.Remote(), true));
io.println(AnyLoud().format(9));
io.println(Loud.make("s"));
io.println(Loud.make(10));
io.println(Loud.make(true));
let reflected = reflect.method(loud, "format");
io.println(reflected(11));
any anyLoud = Loud();
try {
    anyLoud.format([1]);
} catch (Error e) {
    io.println(e.message);
}
`)
	want := "int:1\nLOUD:a\nint:2\nint:3\nint:4\nDEEP:b\nbool:true\nfloat:1.5\nint:5\nint:6\nint:7\nint:8\nremote:c\nbool:true\nany:9\nsmake:s\nimake:10\nbmake:true\nint:11\nno matching overload for Loud.format\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityReflectedMethodsReachInheritedOverloads(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import reflect;
import io;
class Base {
    func value(int n): string { return "base"; }
    func inherited(): string { return "inherited"; }
}
class Child extends Base {
    func value(string n): string { return "child"; }
}
let child = Child();
let reflected = reflect.method(child, "value");
io.println(reflected("x"));
io.println(reflected(7));
io.println(reflect.method(child, "inherited")());
`)
	want := "child\nbase\ninherited\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
