package bytecode_test

import "testing"

const primitiveSpreadProbe = `func attempt(string label, callable f): void {
    try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${typeof(e)} ${e.message}"); }
}
`

func TestParityPrimitiveMethodSpreadTakesListsOnly(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import datetime;
`+primitiveSpreadProbe+`
attempt("list", func(): any { return [0].push(...[3]); });
attempt("list dict", func(): any { return [0].push(...{"value": 3}); });
attempt("list empty dict", func(): any { return [0].push(...{}); });
attempt("list int", func(): any { return [0].push(...5); });
attempt("string dict", func(): any { return "abc".contains(...{"value": "b"}); });
attempt("set dict", func(): any { let s = {1, 2}; return s.contains(...{"value": 1}); });
attempt("dict dict", func(): any { let d = {"a": 1}; return d.get(...{"key": "a"}); });
attempt("int dict", func(): any { return (5).clamp(...{"min": 1, "max": 3}); });
attempt("range dict", func(): any { return (1..5).contains(...{"value": 2}); });
attempt("any dict", func(): any { any xs = [0]; return xs.push(...{"value": 3}); });
attempt("instant dict", func(): any { return datetime.now().format(...{"layout": "2006"}); });
attempt("named and spread", func(): any { return "7".padStart(...[3], pad: "0"); });
attempt("list spread", func(): any { return "7".padStart(...[3, "0"]); });
`)
	want := "list: [0, 3]\n" +
		"list dict: RuntimeError spread argument must be a list\n" +
		"list empty dict: RuntimeError spread argument must be a list\n" +
		"list int: RuntimeError spread argument must be a list\n" +
		"string dict: RuntimeError spread argument must be a list\n" +
		"set dict: RuntimeError spread argument must be a list\n" +
		"dict dict: RuntimeError spread argument must be a list\n" +
		"int dict: RuntimeError spread argument must be a list\n" +
		"range dict: RuntimeError spread argument must be a list\n" +
		"any dict: RuntimeError spread argument must be a list\n" +
		"instant dict: RuntimeError spread argument must be a list\n" +
		"named and spread: RuntimeError named arguments are only supported for Geblang functions and methods\n" +
		"list spread: 007\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nVM=%q\nwant %q", ev, vm, want)
	}
}

func TestParityPrimitiveMethodValueAndDeferSpread(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
`+primitiveSpreadProbe+`
attempt("value dict", func(): any { let xs = [0]; let p = xs.push; p(...{"value": 3}); return xs; });
attempt("value int", func(): any { let p = [0].push; return p(...5); });
attempt("value list", func(): any { let xs = [0]; let p = xs.push; p(...[3]); return xs; });
attempt("value named", func(): any { let p = "7".padStart; return p(...[3], pad: "0"); });
attempt("defer dict", func(): any { let xs = [0]; defer xs.push(...{"value": 3}); return xs; });
attempt("defer int", func(): any { let xs = [0]; defer xs.push(...5); return xs; });
attempt("defer list", func(): any { let xs = [0]; defer xs.push(...[3]); return 1; });
`)
	want := "value dict: RuntimeError spread argument must be a list\n" +
		"value int: RuntimeError spread argument must be a list or dict\n" +
		"value list: [0, 3]\n" +
		"value named: 007\n" +
		"defer dict: RuntimeError spread argument must be a list\n" +
		"defer int: RuntimeError spread argument must be a list or dict\n" +
		"defer list: 1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nVM=%q\nwant %q", ev, vm, want)
	}
}

func TestParityEnumSpread(t *testing.T) {
	donor := `module enumdonor;
export enum Tone {
    Low, High;
    func shade(int amount, int extra = 0): string { return "t${amount + extra}"; }
}
`
	main := `import io;
import enumdonor;
` + primitiveSpreadProbe + `
enum Shape {
    Circle(decimal), Dot;
    func scaled(int factor, int offset = 0): int { return factor + offset; }
}
attempt("local dict", func(): any { return Shape.Dot.scaled(...{"factor": 2, "junk": 1}); });
attempt("local named and dict", func(): any { return Shape.Dot.scaled(offset: 1, ...{"factor": 2}); });
attempt("imported dict", func(): any { return enumdonor.Tone.High.shade(...{"amount": 4, "junk": 1}); });
attempt("constructor dict", func(): any { return Shape.Circle(...{"value": 1.0}); });
attempt("constructor int", func(): any { return Shape.Circle(...5); });
attempt("constructor list", func(): any { return Shape.Circle(...[1.5]); });
`
	ev, vm := parityModuleOutputs(t, map[string]string{"enumdonor.gb": donor}, main)
	want := "local dict: 2\n" +
		"local named and dict: 3\n" +
		"imported dict: t4\n" +
		"constructor dict: RuntimeError spread argument must be a list\n" +
		"constructor int: RuntimeError spread argument must be a list\n" +
		"constructor list: Shape.Circle(1.5)\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nVM=%q\nwant %q", ev, vm, want)
	}
}

func TestParityUnknownInstanceMethodDictSpread(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
`+primitiveSpreadProbe+`
class K { func m(int value): int { return value; } }
attempt("unknown dict", func(): any { any k = K(); return k.zz(...{"value": 1}); });
attempt("unknown int", func(): any { any k = K(); return k.zz(...5); });
attempt("known dict", func(): any { return K().m(...{"value": 4, "extra": 1}); });
`)
	want := "unknown dict: RuntimeError unknown method K.zz\n" +
		"unknown int: RuntimeError spread argument must be a list or dict\n" +
		"known dict: 4\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nVM=%q\nwant %q", ev, vm, want)
	}
}
