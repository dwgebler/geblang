package bytecode_test

import (
	"strings"
	"testing"
)

const stackedDecoratorFramesDonor = `module sdfdonor;
export func plus(func f): func {
    return func(any ...args): any { return f(...args) + 1; };
}
export func times(func f): func {
    return func(any ...args): any { return f(...args) * 2; };
}
export class Box {
    @plus @times
    func m(int x): int { throw RuntimeError("boom"); }
    @plus @times
    static func s(int x): int { throw RuntimeError("boom"); }
}
`

func TestStackedDecoratorFramesMatchOnBothBackends(t *testing.T) {
	source := `import io;
import sdfdonor as d;
func plus(func f): func {
    return func(any ...args): any { return f(...args) + 1; };
}
func times(func f): func {
    return func(any ...args): any { return f(...args) * 2; };
}
func named(func f): func {
    func relay(any ...args): any { return f(...args); }
    return relay;
}
@plus @times
func top(int x): int { throw RuntimeError("boom"); }
class C {
    @plus @times
    func m(int x): int { throw RuntimeError("boom"); }
    @plus @times
    static func s(int x): int { throw RuntimeError("boom"); }
    @plus @times
    async func am(int x): int { throw RuntimeError("boom"); }
    @named @times
    func n(int x): int { throw RuntimeError("boom"); }
}
enum E {
    A;
    @plus @times
    func m(int x): int { throw RuntimeError("boom"); }
}
func show(Error e) {
    io.println(e.stackTrace().frames().slice(0, 3).map(func(any f): string { return "${f.function()}:${f.line()}"; }).join(" "));
}
try { top(1); } catch (Error e) { show(e); }
try { C().m(1); } catch (Error e) { show(e); }
try { C.s(1); } catch (Error e) { show(e); }
try { await C().am(1); } catch (Error e) { show(e); }
try { C().n(1); } catch (Error e) { show(e); }
try { E.A.m(1); } catch (Error e) { show(e); }
try { d.Box().m(1); } catch (Error e) { show(e); }
try { d.Box.s(1); } catch (Error e) { show(e); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"sdfdonor.gb": stackedDecoratorFramesDonor}, source)
	want := strings.Join([]string{
		"top:14 top:7 top:4",
		"m:17 m:7 C.m:4",
		"s:19 s:7 C.s:4",
		"am:21 am:7 C.am:4",
		"n:23 n:7 C.relay:10",
		"m:28 m:7 E.m:4",
		"m:10 m:6 Box.m:3",
		"s:12 s:6 Box.s:3",
	}, "\n") + "\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
