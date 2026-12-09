package bytecode_test

import "testing"

func TestParseArgsShortForms_MatchOnBothBackends(t *testing.T) {
	ev, vm := cliParityOutputs(t, `import io;
import cli;
import args;
dict<string, any> spec = {"ctx": {"type": "string", "short": "c"}, "verbose": {"type": "bool", "short": "v"}, "x": {"type": "bool", "short": "x"}, "n": {"type": "int", "short": "n"}};
for (list<string> argv in [["-cVALUE"], ["-c=VALUE"], ["-vx"], ["-n5"], ["-vcVALUE"], ["-vc", "next"], ["-vq"], ["-nfive"], ["-c", "-vx"], ["-12"], ["-v=false"], ["--", "-cX"], ["-nan"], ["-.5"], ["-c=", "file"]]) {
    dict<string, any> parsed = cli.parseArgs(argv, spec);
    io.println("${argv} ${parsed["ctx"]}|${parsed["verbose"]}|${parsed["x"]}|${parsed["n"]}|${parsed["_"]}|${parsed["error"]}");
}
io.println(args.parse(["-vn7"], spec)["n"]);
`)

	want := `["-cVALUE"] VALUE|false|false|0|[]|null
["-c=VALUE"] VALUE|false|false|0|[]|null
["-vx"] |true|true|0|[]|null
["-n5"] |false|false|5|[]|null
["-vcVALUE"] VALUE|true|false|0|[]|null
["-vc", "next"] next|true|false|0|[]|null
["-vq"] |true|false|0|[]|unknown option: -q
["-nfive"] |false|false|0|[]|option -n: expected integer, got "five"
["-c", "-vx"] -vx|false|false|0|[]|null
["-12"] |false|false|0|["-12"]|null
["-v=false"] |false|false|0|[]|null
["--", "-cX"] |false|false|0|["-cX"]|null
["-nan"] |false|false|0|[]|option -n: expected integer, got "an"
["-.5"] |false|false|0|["-.5"]|null
["-c=", "file"] |false|false|0|["file"]|null
7
`
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
