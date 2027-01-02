package bytecode_test

import "testing"

func TestParityUnknownMethodOfBuiltinClass_NamesTheClass(t *testing.T) {
	source := `import io;
import datetime;
import http;
func run(callable body): void { try { body(); } catch (RuntimeError e) { io.println(e.message); } }
any instant = datetime.Instant;
any response = http.Response;
list<any> args = [5];
run(func(): void { io.println(datetime.Instant.fromUnix(5)); });
run(func(): void { instant.fromUnix(...args); });
run(func(): void { instant.fromUnix(seconds: 5); });
run(func(): void { response.make(5); });
run(func(): void { response.make(status: 5); });
`
	want := "datetime.Instant has no method fromUnix\ndatetime.Instant has no method fromUnix\ndatetime.Instant has no method fromUnix\n" +
		"unknown static method Response.make\nunknown static method Response.make\n"

	evaluated, compiled := parityOutputsStdlib(t, source)

	if evaluated != want || compiled != want {
		t.Fatalf("evaluator:\n%s\nVM:\n%s\nwant:\n%s", evaluated, compiled, want)
	}
}
