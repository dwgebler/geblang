package bytecode_test

import "testing"

func TestCapturingServerHandlerParamsParity(t *testing.T) {
	src := `import io;
import http;
func fetch(callable handler, string path): void {
  let s = http.listen("127.0.0.1:0", handler);
  let r = http.get("http://" + http.serverAddr(s) + path);
  http.close(s);
  io.println("${r.status()} ${r.text()}");
}
func main(): void {
  string prefix = "seen:";
  list<string> tags = ["a", "b"];
  fetch(func(Request q): Response { return http.response(prefix + q.path + ":" + (tags.length() as string)); }, "/x");
  fetch(func(dict<string, any> q): dict<string, any> { return {"status": 200, "body": prefix + (q["path"] as string)}; }, "/y");
  fetch(func(Request q): Response { return http.response("plain " + q.path); }, "/z");
}
main();
`
	want := "200 seen:/x:2\n200 seen:/y\n200 plain /z\n"
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
