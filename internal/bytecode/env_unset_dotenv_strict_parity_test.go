package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParitySysUnsetenv(t *testing.T) {
	t.Setenv("GEB_PARITY_UNSET", "")
	ev, vm := parityOutputsStdlib(t, `import io;
import dotenv;
import sys;
sys.setenv("GEB_PARITY_UNSET", "set");
sys.unsetenv("GEB_PARITY_UNSET");
io.println(sys.getenv("GEB_PARITY_UNSET"));
sys.unsetenv("GEB_PARITY_UNSET");
sys.unsetenv("GEB_PARITY_NEVER_SET_9431");
io.println(sys.environ().hasKey("GEB_PARITY_UNSET"));
dotenv.apply({"GEB_PARITY_UNSET": "file"});
io.println(sys.getenv("GEB_PARITY_UNSET"));
sys.unsetenv("GEB_PARITY_UNSET");
io.println(sys.getenv("GEB_PARITY_UNSET"));
`)
	want := "null\nfalse\nfile\nnull\n"
	if ev != want || vm != want {
		t.Fatalf("unsetenv:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityDotenvAcceptedForms(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import dotenv;
let text = "# comment\n   # indented comment\n\n  \nA=1\n  B  =  two  \nexport C=3\nexport\tD=4\nE=\nF=\"x y # kept\\n\" # note\nG='raw \\n $X'\nH=a#b\nI=v # trailing\nJ=a=b\nexport=e\nK=\"unterminated\r\nA=last\n";
let env = dotenv.parse(text);
for (key in env.keys().sorted()) { io.println(key + "=[" + env[key] + "]"); }
`)
	want := "A=[last]\nB=[two]\nC=[3]\nD=[4]\nE=[]\nF=[x y # kept\n]\nG=[raw \\n $X]\nH=[a#b]\nI=[v]\nJ=[a=b]\nK=[\"unterminated]\nexport=[e]\n"
	if ev != want || vm != want {
		t.Fatalf("accepted forms:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityDotenvStrictLineErrors(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import dotenv;
let cases = [
    "A=1\n# c\n\nsecret-token-value\n",
    "=hidden\n",
    "MY KEY=hidden\n",
    "export ONLYKEY\n",
    "A=\"x\\ny\"\nB=2\nthird\n",
    "A=\"one\ntwo\"\n",
];
for (text in cases) {
    try { dotenv.parse(text); io.println("parsed"); }
    catch (ValueError e) { io.println(e.message); }
}
`)
	want := "dotenv: line 4: expected KEY=VALUE\ndotenv: line 1: empty key\ndotenv: line 1: invalid key\ndotenv: line 1: expected KEY=VALUE\ndotenv: line 3: expected KEY=VALUE\ndotenv: line 2: expected KEY=VALUE\n"
	if ev != want || vm != want {
		t.Fatalf("strict errors:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
	if strings.Contains(ev, "secret") || strings.Contains(ev, "hidden") {
		t.Fatalf("error message echoed line content: %q", ev)
	}
}

func TestParityDotenvLoadErrorNamesPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env.local")
	if err := os.WriteFile(path, []byte("A=1\n\nsk_live_value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsStdlib(t, `import io;
import dotenv;
try { dotenv.load("`+path+`"); }
catch (ValueError e) { io.println(e.message); }
try { dotenv.loadAndApply("`+path+`"); }
catch (ValueError e) { io.println(e.message); }
`)
	line := "dotenv: " + path + ": line 3: expected KEY=VALUE\n"
	want := line + line
	if ev != want || vm != want {
		t.Fatalf("load error:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityDotenvEscapesDecodeInOnePass(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import dotenv;
let text = "A=\"x\\\\ny\"\nB=\"a\\\\\\\\\"\nC=\"a\\\\\"\nD=\"t\\\\tx\\\\\"y\\\\r\"\nE=\"x\\\\\\\\\\\\ny\"\nF=\"q\\\\z\"\nG=\"n\\nt\\tr\\rq\\\"b\\\\\"\nH=\"x\\\\\\ny\"\n";
let env = dotenv.parse(text);
for (key in env.keys().sorted()) {
    io.println(key + "=[" + env[key].replace("\n", "<NL>").replace("\t", "<TAB>").replace("\r", "<CR>") + "]");
}
`)
	want := "A=[x\\ny]\nB=[a\\\\]\nC=[a\\]\nD=[t\\tx\\\"y\\r]\nE=[x\\\\\\ny]\nF=[q\\z]\nG=[n<NL>t<TAB>r<CR>q\"b\\]\nH=[x\\<NL>y]\n"
	if ev != want || vm != want {
		t.Fatalf("dotenv escapes:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
