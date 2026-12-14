package bytecode_test

import "testing"

func TestParityWebRequestCookies_DuplicateName_FirstWins(t *testing.T) {
	// Arrange
	source := `import io;
import web.http;

let req = http.Request({"method": "GET", "path": "/", "headers": {"Cookie": "geb_sid=host; a=1; geb_sid=attacker; =x"}});
io.println(req.cookies());
io.println(req.cookie("geb_sid"));
let split = http.Request({"method": "GET", "path": "/", "headers": {"Cookie": ["geb_sid=first", "geb_sid=second"]}});
io.println(split.cookie("geb_sid"));
io.println(http.requestObject({"method": "GET", "path": "/", "headers": {"Cookie": "k=1; k=2"}}).cookie("k"));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "{\"geb_sid\": \"host\", \"a\": \"1\"}\nhost\nfirst\n1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
