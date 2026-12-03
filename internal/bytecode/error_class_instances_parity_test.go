package bytecode_test

import "testing"

func TestParityErrorClassInstanceMembers(t *testing.T) {
	src := `import io;
interface Hinted {
    func hint(): string;
    func loud(): string { return this.hint().upper(); }
}
class MyErr extends RuntimeError implements Hinted {
    int code = 3;
    func hint(): string { return "h:" + this.message + ":" + (this.code as string); }
    func pick(int x): string { return "int"; }
    func pick(string x): string { return "string"; }
    func scaled(int a, int b = 10): int { return a * b; }
    func self(): MyErr { return this; }
    static func make(): MyErr { return MyErr("made"); }
}
class SubErr extends MyErr {
    func hint(): string { return "sub/" + parent.hint(); }
}
class Labelled extends ValueError {
    string tag;
    func Labelled(string tag) {
        parent("label " + tag);
        this.tag = tag;
        io.println(this.describe());
    }
    func describe(): string { return this.message + "/" + this.tag; }
    func __string(): string { return "<Labelled " + this.tag + ">"; }
}
let e = MyErr("x");
io.println(e.hint());
e.code = 9;
let hint = e.hint;
io.println(hint());
io.println([e.pick(1), e.pick("s"), e.scaled(2), e.scaled(b: 3, a: 2), e.self() is e, MyErr.make().message]);
io.println([e.getMessage(), e.getClass(), e.class, e.name, typeof(e)]);
let s = SubErr("y");
io.println([s.hint(), s.loud(), s instanceof Hinted, s instanceof RuntimeError, s instanceof Error, s instanceof ValueError]);
let l = Labelled("t");
io.println([l as string, "${l}"]);
io.println(MyErr("p"));
try {
    throw SubErr("thrown");
} catch (MyErr c) {
    io.println(c.hint());
}
try {
    try {
        throw SubErr("again");
    } catch (MyErr c) {
        c.code = 42;
        throw c;
    }
} catch (SubErr c2) {
    io.println(c2.hint());
}
`
	want := "h:x:3\n" +
		"h:x:9\n" +
		"[\"int\", \"string\", 20, 6, true, \"made\"]\n" +
		"[\"x\", \"MyErr\", \"MyErr\", \"MyErr\", MyErr]\n" +
		"[\"sub/h:y:3\", \"SUB/H:Y:3\", true, true, true, false]\n" +
		"label t/t\n" +
		"[\"<Labelled t>\", \"<Labelled t>\"]\n" +
		"MyErr: p\n" +
		"sub/h:thrown:3\n" +
		"sub/h:again:42\n"
	ev, vm := parityOutputs(t, src)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityErrorClassInstancesAcrossModules(t *testing.T) {
	donor := `module ecidonor;
export interface Coded {
    func code(): int;
    func describe(): string { return this.message + "#" + (this.code() as string); }
}
export class LibErr extends RuntimeError implements Coded {
    int n = 7;
    func code(): int { return this.n; }
    func bump(int step = 1): LibErr {
        this.n = this.n + step;
        return this;
    }
    static func make(string m): LibErr { return LibErr(m); }
}
export func fail(string m): void { throw LibErr(m); }
export func hintOf(any e): string { return e.hint(); }
export func rethrowBumped(callable body): void {
    try {
        body();
    } catch (LibErr e) {
        e.bump(10);
        throw e;
    }
}
`
	main := `import io;
import ecidonor;
class MyErr extends RuntimeError {
    func hint(): string { return "h:" + this.message; }
}
class SubLib extends ecidonor.LibErr {
    func code(): int { return parent.code() * 2; }
}
let l = ecidonor.LibErr("lib");
io.println([l.code(), l.describe(), l.bump().bump(step: 2).code(), ecidonor.LibErr.make("st").code()]);
let sl = SubLib("sl");
io.println([sl.code(), sl.describe(), sl instanceof ecidonor.Coded, ecidonor.hintOf(MyErr("far"))]);
try {
    ecidonor.fail("far");
} catch (ecidonor.LibErr c) {
    io.println(c.describe());
}
try {
    ecidonor.rethrowBumped(() => ecidonor.fail("bumped"));
} catch (ecidonor.LibErr c) {
    io.println(c.describe());
}
try {
    ecidonor.rethrowBumped(func(): void { throw SubLib("sub"); });
} catch (SubLib c) {
    io.println(c.describe());
}
`
	want := "[7, \"lib#7\", 10, 7]\n" +
		"[14, \"sl#14\", true, \"h:far\"]\n" +
		"far#7\n" +
		"bumped#17\n" +
		"sub#34\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"ecidonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityErrorClassInstanceModifiersAndNatives(t *testing.T) {
	src := `import io;
import errors;
import json;
import reflect;
@immutable
class FrozenErr extends RuntimeError {
    int v = 1;
}
class Box<T> extends RuntimeError {
    T payload;
    func Box(T payload) {
        parent("box");
        this.payload = payload;
    }
    func get(): T { return this.payload; }
}
class TrackedErr extends RuntimeError {
    func ~TrackedErr() { io.println("destroyed " + this.message); }
}
class MyErr extends RuntimeError {
    int code = 3;
    func hint(): string { return "h:" + this.message + ":" + (this.code as string); }
}
let f = FrozenErr("fz");
try {
    f.v = 2;
} catch (ImmutableError ie) {
    io.println(ie.message);
}
let b = Box<int>(4);
io.println([b.get(), reflect.typeBindings(b)]);
let t = TrackedErr("gone");
del t;
let e = MyErr("n");
reflect.setField(e, "code", 5);
io.println([reflect.getField(e, "code"), dir(e), json.stringify(e), reflect.method(e, "hint")()]);
let w = errors.wrap(e, "ctx");
io.println([w.message, w instanceof MyErr, errors.is(w, "RuntimeError"), w.hint(), w is e, errors.hasStackTrace(w)]);
io.println(errors.message(e) + " " + errors.class(e));
`
	want := "cannot modify frozen instance of FrozenErr\n" +
		"[4, {\"T\": \"int\"}]\n" +
		"destroyed gone\n" +
		"[5, [\"code\", \"hint\"], \"{\\\"code\\\":5}\", \"h:n:5\"]\n" +
		"[\"ctx: n\", true, true, \"h:ctx: n:5\", false, false]\n" +
		"n MyErr\n"
	ev, vm := parityOutputs(t, src)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
