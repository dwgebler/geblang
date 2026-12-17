package bytecode_test

import "testing"

func TestDecimalExponentLimit_HugeExponent_RaisesOnBothBackends(t *testing.T) {
	src := `import io;
import json;
try { json.parse("[1e99999999]"); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
try { let d = "1e-99999999" as decimal; } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
io.println("1e99999999".isDecimal());
io.println(("1e-10000" as decimal) > 0);
`
	want := "ParseError: decimal exponent 99999999 out of range (limit 10000)\n" +
		"ValueError: decimal exponent -99999999 out of range (limit 10000)\n" +
		"false\ntrue\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestNumberDigitLimit_OverlongText_RaisesOnBothBackends(t *testing.T) {
	src := `import io;
import json;
string digits = "7".repeat(10001);
try { json.parse("[" + digits + "]"); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
try { let n = digits as decimal; } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
try { let n = digits.toInt(16); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
io.println(digits.toIntOrNull());
io.println(("7".repeat(10000) as int) > 0);
`
	want := "ParseError: number has more than 10000 digits\n" +
		"ValueError: number has more than 10000 digits\n" +
		"ValueError: string.toInt: number has more than 10000 digits\n" +
		"null\ntrue\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestXmlTreeLimits_DeepAndLargeDocuments_RaiseOnBothBackends(t *testing.T) {
	src := `import io;
import xml;
string deep = "<a>".repeat(513) + "</a>".repeat(513);
try { xml.parse(deep); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
string flat = "<r>" + "<a/>".repeat(10) + "</r>";
try { xml.parse(flat, {"maxNodes": 5}); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
io.println(xml.validate(deep));
let r = xml.reader(deep);
int count = 0;
let ev = r.next();
while (ev != null) { count = count + 1; ev = r.next(); }
r.close();
io.println(count);
`
	want := "ParseError: xml: maximum nesting depth exceeded\n" +
		"ParseError: xml: document has more than 5 elements\n" +
		"false\n1026\n"

	ev, vm := parityOutputsStdlib(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestTomlDepthLimit_DeepKeys_RaiseOnBothBackends(t *testing.T) {
	src := `import io;
import toml;
try { toml.parse("a" + ".a".repeat(128) + " = 1"); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
try { toml.parse("a = " + "{b=".repeat(128) + "1" + "}".repeat(128)); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
io.println(toml.parse("a" + ".a".repeat(127) + " = 1").length());
`
	want := "ParseError: toml: maximum nesting depth exceeded\n" +
		"ParseError: toml: maximum nesting depth exceeded\n1\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestImagePixelLimit_OversizedHeader_RaisesOnBothBackends(t *testing.T) {
	src := `import io;
import image;
import bytes;
try { image.loadBytes(bytes.fromHex("89504e470d0a1a0a0000000d4948445200004e2000004e200806000000e37046390000000b49444154789c63604005000010000139bd8f650000000049454e44ae426082")); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
try { image.blank(100000, 100000); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
io.println(image.loadBytes(image.blank(4, 3).encode("png"), {"maxPixels": 12}).width());
`
	want := "ValueError: image.load: 20000x20000 image exceeds 50000000 pixels\n" +
		"ValueError: image.blank: 100000x100000 image exceeds 50000000 pixels\n4\n"

	ev, vm := parityOutputsStdlib(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestPcreTimeout_Backtracking_RaisesTimeoutErrorOnBothBackends(t *testing.T) {
	src := `import io;
import pcre;
let p = pcre.compile("^(a+)+$", "", {"timeoutMs": 20});
try { p.test("a".repeat(40) + "b"); } catch (TimeoutError e) { io.println(e.message); }
io.println(pcre.test("^(a+)+$", "aaaa"));
`
	want := "pcre.test: match exceeded 20ms\ntrue\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestMarkdownNestingLimit_DeepLists_RaiseOnBothBackends(t *testing.T) {
	src := `import io;
import markdown;
try { markdown.renderHtml("- ".repeat(101) + "x"); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
io.println(markdown.renderHtml("- ".repeat(150) + "x", {"maxNesting": 200}).contains("<li>x</li>"));
`
	want := "ValueError: markdown.renderHtml: nesting deeper than 100 levels\ntrue\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestJsonValueBudget_MaxValues_RaiseOnBothBackends(t *testing.T) {
	src := `import io;
import json;
io.println(json.parse("[1,2]", {"maxValues": 3}));
try { json.parse("[1,[2]]", {"maxValues": 3}); } catch (ParseError e) { io.println("${typeof(e)}: ${e.message}"); }
io.println(json.validate("{\"a\":1}", {"maxValues": 1}));
`
	want := "[1, 2]\nParseError: json: document has more than 3 values\nfalse\n"

	ev, vm := parityOutputs(t, src)

	if ev != vm || ev != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
