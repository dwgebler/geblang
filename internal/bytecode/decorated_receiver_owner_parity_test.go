package bytecode_test

import "testing"

const receiverOwnerDonor = `module rodonor;
let saved = [];
let fns = [];
let kept = [];
class Wrap { any n; func Wrap(any n) { this.n = n; } func call(any a, any b): any { return (this.n)(a, b); } }
class Relay { int i; func Relay(int i) { this.i = i; } func call(int x): any { return kept[this.i](x); } }
export func keep(any next): any { saved.push(next); return next; }
export func wrap(any next): any { return Wrap(next).call; }
export func relayed(any next): any { kept.push(next); return Relay(kept.length() - 1).call; }
export func stash(any f): void { fns.push(f); }
export func callStashed(int x): any { return fns[fns.length() - 1](x); }
export func invokeSaved(int x): any { return saved[0](x); }
export func invokeSavedNamed(int x): any { return saved[0](x: x); }
export func gen(): any { yield "got ${fns[0](1)}"; }
`

const receiverOwnerRelay = `module rorelay;
import rodonor;
export func viaRelay(int x): any { return rodonor.invokeSaved(x); }
`

const receiverOwnerClasses = `module rocls;
from rodonor import keep, wrap, relayed, invokeSaved;
from rorelay import viaRelay;
export class Acc {
    int id;
    func Acc(int id) { this.id = id; }
    @keep func m(int x): int { return x + this.id; }
    @relayed func r(int x): int { return x - this.id; }
}
export class Sync {
    int id;
    func Sync(int id) { this.id = id; }
    @wrap func direct(any a, any b): any { try { return "got ${invokeSaved(1)}"; } catch (Error e) { return "err"; } }
    @wrap func relay(any a, any b): any { try { return "got ${viaRelay(1)}"; } catch (Error e) { return "err"; } }
    @wrap func nested(any a, any b): any {
        let first = Acc(5).m(1);
        let second = Acc(3).r(10);
        try { return "got ${first} ${second} ${invokeSaved(1)}"; } catch (Error e) { return "err ${first} ${second}"; }
    }
}
`

func receiverOwnerOutputs(t *testing.T, main string) (string, string) {
	t.Helper()
	return parityModuleOutputs(t, map[string]string{"rodonor.gb": receiverOwnerDonor, "rorelay.gb": receiverOwnerRelay, "rocls.gb": receiverOwnerClasses}, main)
}

func TestSavedDecoratedBodyNeverBorrowsAnotherCallsReceiverOnBothBackends(t *testing.T) {
	ev, vm := receiverOwnerOutputs(t, `import io;
from rodonor import keep, wrap, invokeSaved, invokeSavedNamed, stash, callStashed, gen;
from rorelay import viaRelay;
let local = [];
func keepLocal(any next): any { local.push(next); return next; }
func invokeLocal(int x): any { return local[0](x); }
class Acc {
    int id;
    func Acc(int id) { this.id = id; }
    @keep func m(int x): int { return x + this.id; }
    @keepLocal func n(int x): int { return x * this.id; }
    @wrap func viaGen(any a, any b): any {
        stash(invokeSaved);
        try { for (v in gen()) { return v; } } catch (Error e) { return "err"; }
        return "none";
    }
}
class Sync {
    int id;
    func Sync(int id) { this.id = id; }
    @wrap func direct(any a, any b): any { try { return "got ${invokeSaved(1)}"; } catch (Error e) { return "err"; } }
    @wrap func named(any a, any b): any { try { return "got ${invokeSavedNamed(1)}"; } catch (Error e) { return "err"; } }
    @wrap func relay(any a, any b): any { try { return "got ${viaRelay(1)}"; } catch (Error e) { return "err"; } }
    @wrap func sameModule(any a, any b): any { try { return "got ${invokeLocal(1)}"; } catch (Error e) { return "err"; } }
    @wrap func closure(any a, any b): any {
        stash((int x) => invokeSaved(x));
        try { return "got ${callStashed(1)}"; } catch (Error e) { return "err"; }
    }
    @wrap func ownClosure(any a, any b): any {
        stash((int x) => x + this.id);
        try { return "got ${callStashed(1)}"; } catch (Error e) { return "err"; }
    }
    @wrap async func later(any a, any b): any { try { return "got ${invokeSaved(1)}"; } catch (Error e) { return "err"; } }
}
io.println(Acc(5).m(1));
io.println(Acc(4).n(2));
io.println(Sync(7).direct(1, 2));
io.println(Sync(7).named(1, 2));
io.println(Sync(7).relay(1, 2));
io.println(Sync(7).sameModule(1, 2));
io.println(Sync(7).closure(1, 2));
io.println(Sync(7).ownClosure(1, 2));
io.println(await Sync(7).later(1, 2));
io.println(Acc(9).viaGen(1, 2));
`)
	want := "6\n8\nerr\nerr\nerr\nerr\nerr\ngot 8\nerr\nerr\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestNestedDecoratedCallGetsItsOwnReceiverOnBothBackends(t *testing.T) {
	ev, vm := receiverOwnerOutputs(t, `import io;
from rodonor import keep, wrap, relayed, stash, callStashed;
func apply(any f, int x): any { return f(x); }
class Acc {
    int id;
    func Acc(int id) { this.id = id; }
    @keep func m(int x): int { return x + this.id; }
    @relayed func r(int x): int { return x - this.id; }
}
class Sync {
    int id;
    func Sync(int id) { this.id = id; }
    @wrap func methodValue(any a, any b): any {
        let f = Acc(5).m;
        let g = Acc(3).r;
        stash(g);
        return "got ${apply(f, 1)} ${apply(g, 10)} ${callStashed(10)}";
    }
    @wrap func nested(any a, any b): any { return "got ${Acc(5).m(1)} ${Acc(3).r(10)}"; }
    @wrap func recurse(any a, any b): any {
        if (a > 0) { return "${this.id}:" + this.recurse(a - 1, b); }
        return "${this.id}";
    }
}
io.println(Acc(3).r(10));
io.println(Sync(7).methodValue(1, 2));
io.println(Sync(7).nested(1, 2));
io.println(Sync(7).recurse(2, 0));
`)
	want := "7\ngot 6 7 7\ngot 6 7\n7:7:7\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestImportedDecoratedClassesKeepReceiversApartOnBothBackends(t *testing.T) {
	ev, vm := receiverOwnerOutputs(t, `import io;
from rocls import Acc, Sync;
class Sub extends Sync {
    func Sub(int id) { parent(id); }
}
io.println(Acc(5).m(1));
io.println(Sync(7).direct(1, 2));
io.println(Sync(7).relay(1, 2));
io.println(Sync(7).nested(1, 2));
io.println(Sub(8).direct(1, 2));
io.println(Sub(8).nested(1, 2));
`)
	want := "6\nerr\nerr\nerr 6 7\nerr\nerr 6 7\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
