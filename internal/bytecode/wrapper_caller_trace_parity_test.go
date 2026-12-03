package bytecode_test

import "testing"

const wrapperTraceDonor = `module wrapdonor;
import io;
import errors;

export func show(string label, Error e): void {
    let names = [];
    for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
    io.println("${label}: ${names}");
}

export func f(): void {
    any z = 0;
    try { let q = 1 / z; } catch (Error e) { show("f", e); }
}

export class Base {
    func Base() {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("ctor", e); }
    }
}

export class Mid extends Base {
    func Mid(int n) {
        parent();
    }
}

export class Dun {
    func __string(): string {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("string", e); }
        return "d";
    }

    func __index(any k): any {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("index", e); }
        return k;
    }

    func __add(any o): any {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("add", e); }
        return this;
    }

    func __neg(): any {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("neg", e); }
        return this;
    }

    func __eq(any o): bool {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("eq", e); }
        return true;
    }

    func __lt(any o): bool {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("lt", e); }
        return false;
    }

    func __get(string name): any {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("get", e); }
        return name;
    }

    func __iter(): any {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("iter", e); }
        return [1];
    }
}

export func wrapIt(any fn): any {
    return () => fn();
}

export class Deco {
    @wrapIt
    func run(): void {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("deco", e); }
    }
}

@wrapIt
export func decoFn(): void {
    any z = 0;
    try { let q = 1 / z; } catch (Error e) { show("decofn", e); }
}

export class Stat {
    @wrapIt
    static func run(): void {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("static", e); }
    }
}
`

const wrapperTraceMain = `import io;
import errors;
import wrapdonor;

func twice(any fn): any {
    return () => fn();
}

func wrap(any fn): any {
    return () => fn();
}

class Implicit extends wrapdonor.Base {
}

class Explicit extends wrapdonor.Base {
    func Explicit() {
        parent();
    }
}

class Deep extends wrapdonor.Mid {
    func Deep() {
        parent(1);
    }
}

class Kid extends wrapdonor.Dun {
}

class K {
    @wrap
    func caught(): void {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { wrapdonor.show("method", e); }
    }

    @wrap
    func imported(): void {
        wrapdonor.f();
    }

    @twice
    @wrap
    func stacked(): void {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { wrapdonor.show("stacked", e); }
    }

    func mapped(): void {
        let tag = "m";
        let r = [1].map((int i) => { wrapdonor.f(); return tag; });
    }
}

@wrap
func fn(): void {
    any z = 0;
    try { let q = 1 / z; } catch (Error e) { wrapdonor.show("func", e); }
}

func build(): void {
    Implicit();
    Explicit();
    Deep();
}

func callbacks(): void {
    let tag = "x";
    let a = [1].map((int i) => { wrapdonor.f(); return tag; });
    let b = [1, 2].filter((int i) => { wrapdonor.f(); return i > tag.length(); });
}

func dunders(): void {
    let d = wrapdonor.Dun();
    let s = d as string;
    let t = "${d}";
    io.println(d);
    let v = d[1];
    let w = d + 1;
    let k = "${Kid()}";
    let n = -d;
    let e = d == wrapdonor.Dun();
    let g = d.missing;
    let o = [d, wrapdonor.Dun()].sort();
    for (x in d) { }
}

class L {
    func __string(): string {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { wrapdonor.show("local", e); }
        return "l";
    }
}

class LKid extends L {
}

func locals(): void {
    let s = "${L()}";
    let t = LKid() as string;
}

func statics(): void {
    wrapdonor.Stat.run();
}

func decorated(): void {
    wrapdonor.Deco().run();
    wrapdonor.decoFn();
}

build();
K().caught();
K().imported();
K().stacked();
K().mapped();
fn();
callbacks();
dunders();
locals();
decorated();
statics();
`

const wrapperTraceWant = `ctor: ["Base.Base:19", "build:63", "<top level>:114"]
ctor: ["Base.Base:19", "Explicit.Explicit:18", "build:64", "<top level>:114"]
ctor: ["Base.Base:19", "Mid.Mid:25", "Deep.Deep:24", "build:65", "<top level>:114"]
method: ["caught:35", "K.caught:10", "<top level>:115"]
f: ["f:13", "imported:40", "K.imported:10", "<top level>:116"]
stacked: ["stacked:47", "stacked:10", "K.stacked:6", "<top level>:117"]
f: ["f:13", "<closure>:52", "K.mapped:52", "<top level>:118"]
func: ["fn:59", "fn:10", "<top level>:119"]
f: ["f:13", "<closure>:70", "callbacks:70", "<top level>:120"]
f: ["f:13", "<closure>:71", "callbacks:71", "<top level>:120"]
f: ["f:13", "<closure>:71", "callbacks:71", "<top level>:120"]
string: ["Dun.__string:32", "dunders:76", "<top level>:121"]
string: ["Dun.__string:32", "dunders:77", "<top level>:121"]
string: ["Dun.__string:32", "dunders:78", "<top level>:121"]
d
index: ["Dun.__index:38", "dunders:79", "<top level>:121"]
add: ["Dun.__add:44", "dunders:80", "<top level>:121"]
string: ["Dun.__string:32", "dunders:81", "<top level>:121"]
neg: ["Dun.__neg:50", "dunders:82", "<top level>:121"]
eq: ["Dun.__eq:56", "dunders:83", "<top level>:121"]
get: ["Dun.__get:68", "dunders:84", "<top level>:121"]
lt: ["Dun.__lt:62", "dunders:85", "<top level>:121"]
lt: ["Dun.__lt:62", "dunders:85", "<top level>:121"]
iter: ["Dun.__iter:74", "dunders:86", "<top level>:121"]
local: ["L.__string:92", "locals:101", "<top level>:122"]
local: ["L.__string:92", "locals:102", "<top level>:122"]
deco: ["run:87", "Deco.run:80", "decorated:110", "<top level>:123"]
decofn: ["decoFn:94", "decoFn:80", "decorated:111", "<top level>:123"]
static: ["run:101", "Stat.run:80", "statics:106", "<top level>:124"]
`

// TestWrapperRunsKeepCallerFramesParity pins caught traces inside wrapper runs: imported parent constructors, decorated calls, HOF callbacks and implicit dunders.
func TestWrapperRunsKeepCallerFramesParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"wrapdonor.gb": wrapperTraceDonor}, wrapperTraceMain)
	if ev != vm {
		t.Fatalf("wrapper traces diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != wrapperTraceWant {
		t.Fatalf("vm traces:\n%s\nwant:\n%s", vm, wrapperTraceWant)
	}
}
