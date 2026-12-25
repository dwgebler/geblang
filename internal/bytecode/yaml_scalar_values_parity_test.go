package bytecode_test

import "testing"

const yamlScalarRows = `
list<list<string>> rows = [
    ["2026-01-01", "string 2026-01-01"],
    ["2026-01-01T10:00:00Z", "string 2026-01-01T10:00:00Z"],
    ["2026-01-01 10:00:00", "string 2026-01-01 10:00:00"],
    ["2026-1-2", "string 2026-1-2"],
    ["!!timestamp 2026-01-01", "string 2026-01-01"],
    ["'2026-01-01'", "string 2026-01-01"],
    ["!!str 2026-01-01", "string 2026-01-01"],
    ["12345678901234567890123", "int 12345678901234567890123"],
    ["-12345678901234567890123", "int -12345678901234567890123"],
    ["+12345678901234567890123", "int 12345678901234567890123"],
    ["123_456_789_012_345_678_901_234", "int 123456789012345678901234"],
    ["9223372036854775807", "int 9223372036854775807"],
    ["9223372036854775808", "int 9223372036854775808"],
    ["-9223372036854775808", "int -9223372036854775808"],
    ["-9223372036854775809", "int -9223372036854775809"],
    ["18446744073709551615", "int 18446744073709551615"],
    ["0xFFFFFFFFFFFFFFFF", "int 18446744073709551615"],
    ["!!int 12345678901234567890123", "int 12345678901234567890123"],
    ["!!int '42'", "int 42"],
    ["!!int abc", "error"],
    ["!!timestamp soon", "error"],
    ["1_000_000", "int 1000000"],
    ["0x1F", "int 31"],
    ["0o17", "int 15"],
    ["017", "int 15"],
    ["0b101", "int 5"],
    ["-0", "int 0"],
    ["0", "int 0"],
    ["0x52908400098527886E0F7030069857D2E4169EE7", "string 0x52908400098527886E0F7030069857D2E4169EE7"],
    ["0123456789012345678901234", "float 1.2345678901234569e+23"],
    ["!!float 5", "float 5"],
    ["!!float 12345678901234567890123", "float 1.2345678901234568e+22"],
    ["!!str 12345678901234567890123", "string 12345678901234567890123"],
    ["'12345678901234567890123'", "string 12345678901234567890123"],
    ["1e400", "string 1e400"],
    ["1e-400", "float 0"],
    [".inf", "float +Inf"],
    [".nan", "float NaN"],
    ["123.5", "float 123.5"],
    ["12e2", "float 1200"],
    ["!!binary aGVsbG8=", "string hello"],
    ["yes", "string yes"],
    ["True", "bool true"],
    ["~", "null null"],
    ["_5", "string _5"],
    ["5_", "int 5"],
    ["+", "string +"],
    ["!thing 5", "string 5"],
    ["9".repeat(400), "int " + "9".repeat(400)]
];
func describe(any v): string {
    return "${typeof(v)} ${v}";
}
func parsed(string text): string {
    try { return describe(yaml.parse(text)["k"]); } catch (ParseError e) { return "error"; }
}
func read(string text): string {
    let r = yaml.reader(text);
    string out = "none";
    while (r.hasNext()) {
        let ev = r.next();
        if (ev["type"] == "value") { out = describe(ev["value"]); }
        if (ev["type"] == "error") { out = "error"; }
    }
    return out;
}
int bad = 0;
for (row in rows) {
    string aliased = "a: &x " + row[0] + "\nk: *x";
    for (got in [parsed("k: " + row[0]), read("k: " + row[0]), parsed(aliased), read(aliased)]) {
        if (got != row[1]) {
            bad = bad + 1;
            io.println(row[0] + " gave " + got);
        }
    }
}
io.println("rows ${rows.length()} bad ${bad}");
`

func TestYAMLScalars_ParseAndReader_AgreeOnBothBackends(t *testing.T) {
	src := "import io;\nimport yaml;\n" + yamlScalarRows

	ev, vm := parityOutputsStdlib(t, src)

	if want := "rows 49 bad 0\n"; ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestYAMLTypedFields_DatesAndLongIntegers_MatchOnBothBackends(t *testing.T) {
	src := `import io;
import json;
import yaml;
import datetime;
import freeze;
class At { datetime.Instant at; }
class Ats { list<datetime.Instant> at; }
class Text { string at; }
class Whole { int n; }
class Real { float n; }
class Exact { decimal n; }
class Base { datetime.Instant at; int n; }
class Sub extends Base { string s; }
class Built { datetime.Instant at; func Built(datetime.Instant at) { this.at = at; } }
for (text in ["2026-01-01", "2026-1-2", "2026-01-01 10:00:00", "2026-01-01T10:00:00+02:00", "2026-01-01t10:00:00Z"]) {
    io.println(yaml.parseAs("at: " + text, At).at);
}
io.println(yaml.parseAs("at: &d 2026-01-01\n", Built).at);
io.println(yaml.parseAs("at: [&d 2026-01-01, *d]\n", Ats).at.length());
let sub = yaml.parseAs("{at: 2026-01-01, n: 12345678901234567890123, s: 2026-01-01}", Sub);
io.println("${sub.at} ${sub.n} ${sub.s}");
io.println(yaml.parseAs("at: 2026-01-01", Text).at);
io.println(yaml.parseAs("n: 12345678901234567890123", Whole).n);
io.println(yaml.parseAs("n: 12345678901234567890123", Real).n);
io.println(yaml.parseAs("n: 12345678901234567890123", Exact).n);
try { yaml.parseAs("at: soon", At); } catch (Error e) { io.println("${typeof(e)}"); }
try { json.parseAs("{\"at\": \"2026-01-01\"}", At); } catch (Error e) { io.println("${typeof(e)}"); }
dict<any, any> keyed = {};
keyed[yaml.parse("k: 12345678901234567890123")["k"]] = 1;
io.println(keyed[12345678901234567890123]);
io.println(freeze.deep(yaml.parse("k: 12345678901234567890123"))["k"]);
`
	want := `2026-01-01T00:00:00Z
2026-01-02T00:00:00Z
2026-01-01T10:00:00Z
2026-01-01T08:00:00Z
2026-01-01T10:00:00Z
2026-01-01T00:00:00Z
2
2026-01-01T00:00:00Z 12345678901234567890123 2026-01-01
2026-01-01
12345678901234567890123
1.2345678901234568e+22
12345678901234567890123.0
TypeError
TypeError
1
12345678901234567890123
`

	ev, vm := parityOutputsStdlib(t, src)

	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestYAMLParseAs_AliasedLongDecimalText_IsBoundedOnBothBackends(t *testing.T) {
	src := `import io;
import yaml;
class D { list<decimal> l; }
string text = "0." + "1".repeat(9990);
io.println(yaml.parseAs("a: &x '" + text + "'\nl: [" + "*x,".repeat(500) + "]", D).l.length());
try {
    yaml.parseAs("a: &x '" + text + "'\nl: [" + "*x,".repeat(50000) + "]", D);
} catch (Error e) {
    io.println(e.message.contains("aliases expand to more than"));
}
`
	want := "500\ntrue\n"

	ev, vm := parityOutputsStdlib(t, src)

	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestYAMLStringify_NumberAndDateText_ReadsBackOnBothBackends(t *testing.T) {
	src := `import io;
import yaml;
class Box { any v; func Box(any v) { this.v = v; } }
list<any> values = [
    9223372036854775808, -9223372036854775809, 12345678901234567890123, "9".repeat(400) as int,
    "9223372036854775808", "12345678901234567890123", "9".repeat(400), "-" + "9".repeat(400), "+" + "9".repeat(400),
    "9".repeat(10000), "9".repeat(20000), "1" + "_0".repeat(400), "0" + "9".repeat(400), "2026-01-01", "2026-01-01 10:00:00",
    "2026-01-01T10:00:00Z", "2026-1-2", "017", "0x1F", "1e400", ".inf", "1_000", "42", "-7", "5_", "true", "~"
];
int bad = 0;
for (v in values) {
    let back = yaml.parse(yaml.stringify({"k": v, "l": [v]}));
    let boxed = yaml.parse(yaml.stringify(Box(v)));
    if (typeof(back["k"]) != typeof(v) || back["k"] != v || back["l"][0] != v || boxed["v"] != v) {
        bad = bad + 1;
        io.println("${v}".substring(0, 20) + " changed");
    }
    if (typeof(yaml.parse(yaml.stringify(v))) != typeof(v)) {
        bad = bad + 1;
        io.println("${v}".substring(0, 20) + " changed at the top level");
    }
}
io.println("bad ${bad}");
io.println(yaml.stringify({"n": 9223372036854775808, "s": "9223372036854775808"}));
`

	ev, vm := parityOutputsStdlib(t, src)

	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "bad 0\n\"n\": 9223372036854775808\ns: \"9223372036854775808\"\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
