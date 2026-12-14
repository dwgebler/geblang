package bytecode_test

import "testing"

func TestParityNativeOverloads_VariadicProcessAndRequestForms_Run(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import process;

class Runner {
    func echo(string a, string b): string {
        return process.run("echo", a, b).stdout();
    }
}

let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 201, "body": req["method"] as string};
});
string base = "http://" + http.serverAddr(server) + "/";
io.print(process.run("echo", "a", "b").stdout());
io.print(Runner().echo("c", "d"));
process.Process p = process.start("echo", "x", "y");
io.print(p.readStdout());
io.println(p.wait());
let resp = http.request("POST", base, "body");
io.println("${resp.status()} ${resp.body()}");
http.close(server);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "a b\nc d\nx y\n0\n201 POST\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
