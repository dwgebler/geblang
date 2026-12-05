package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const deferredClosureTraceDonor = `module dctdonor;
export func fail(): void { throw ValueError("donor"); }
export class Box {
    func boom(): void { throw ValueError("box"); }
}
func passThrough(callable f): callable { return f; }
@passThrough
export func decorated(): void { throw ValueError("decorated"); }
export class Holder {
    string label = "method";
    func Holder(bool fail) {
        if (fail) { defer (func(): void { throw ValueError("ctor"); })(); }
    }
    func run(): void {
        defer (func(): void { throw ValueError(this.label); })();
    }
}
func rows(): generator<int> {
    defer (func(): void { throw ValueError("generator"); })();
    yield 1;
}
export func drain(): void { for (v in rows()) { } }
export func deferClosure(): void {
    defer (func(): void { throw ValueError("donor closure"); })();
}
`

func TestParityDeferredClosureTraceFrames(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dctdonor.gb"), []byte(deferredClosureTraceDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	// The main program has no classes or generators: they move deferred closures off the inline call path.
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import errors;
import dctdonor;
func show(ValueError e): void {
    io.println(errors.frames(e).map(func(dict<string, any> f): string { return "${f["function"]}@${f["line"]}"; }).join(" "));
}
func viaClosure(): void {
    defer (func(): void { throw ValueError("closure"); })();
}
func viaCapture(string m): void {
    defer (func(): void { throw ValueError(m); })();
}
func viaVariable(): void {
    let c = func(): void { throw ValueError("variable"); };
    defer c();
}
func viaBound(): void {
    let b = dctdonor.Box().boom;
    defer b();
}
func viaImported(): void {
    let f = dctdonor.fail;
    defer f();
}
func viaDecorated(): void {
    defer dctdonor.decorated();
}
func outer(): void { viaClosure(); }
try { outer(); } catch (ValueError e) { show(e); }
try { viaCapture("c"); } catch (ValueError e) { show(e); }
try { viaVariable(); } catch (ValueError e) { show(e); }
try { viaBound(); } catch (ValueError e) { show(e); }
try { viaImported(); } catch (ValueError e) { show(e); }
try { viaDecorated(); } catch (ValueError e) { show(e); }
try { dctdonor.Holder(false).run(); } catch (ValueError e) { show(e); }
try { dctdonor.Holder(true); } catch (ValueError e) { show(e); }
try { dctdonor.drain(); } catch (ValueError e) { show(e); }
try { dctdonor.deferClosure(); } catch (ValueError e) { show(e); }
`)
	if ev != vm {
		t.Fatalf("evaluator output:\n%s\nvm output:\n%s", ev, vm)
	}
	want := "<closure>@8 viaClosure@8 outer@28 <top level>@29\n" +
		"<closure>@11 viaCapture@11 <top level>@30\n" +
		"<closure>@14 viaVariable@15 <top level>@31\n" +
		"Box.boom@4 viaBound@19 <top level>@32\n" +
		"fail@2 viaImported@23 <top level>@33\n" +
		"decorated@8 viaDecorated@26 <top level>@34\n" +
		"<closure>@15 Holder.run@15 <top level>@35\n" +
		"<closure>@12 Holder.Holder@12 <top level>@36\n" +
		"<closure>@19 rows@19 drain@22 <top level>@37\n" +
		"<closure>@24 deferClosure@24 <top level>@38\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
}
