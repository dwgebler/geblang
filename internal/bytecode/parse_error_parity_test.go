package bytecode_test

import "testing"

const parseErrorParitySource = `import io;
import json;
import yaml;
import toml;
import xml;
import csv;
import http;

class Point { int x = 0; }

func report(string label, any parse): void {
    try {
        parse();
    } catch (ParseError e) {
        io.println("${label} ${typeof(e)} ${e.line}:${e.column}:${e.offset} ${e instanceof RuntimeError}");
    }
}

report("json", func(): any { return json.parse('{"a": '); });
report("parseAs", func(): any { return json.parseAs('{"x": ', Point); });
report("yaml", func(): any { return yaml.parse("a: [1"); });
report("toml", func(): any { return toml.parse("a = "); });
report("xml", func(): any { return xml.parse("<a><b></a>"); });
report("csv", func(): any { return csv.parse("a,\"b\nc"); });
report("request", func(): any { return http.Request({"method": "POST", "path": "/", "body": "{"}).json(); });
try {
    json.parse("nope");
} catch (RuntimeError e) {
    io.println("runtime ${typeof(e)}");
}
`

func TestParseErrorFromEveryParser_MatchesOnBothBackends(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, parseErrorParitySource)

	want := "json ParseError 1:6:7 true\n" +
		"parseAs ParseError 1:6:7 true\n" +
		"yaml ParseError 1:0:-1 true\n" +
		"toml ParseError 1:4:4 true\n" +
		"xml ParseError 1:10:10 true\n" +
		"csv ParseError 2:2:-1 true\n" +
		"request ParseError 1:1:2 true\n" +
		"runtime ParseError\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
