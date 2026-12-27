package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestSharedVariables_FirstCachedAndBuiltRuns_GiveTheSameResult(t *testing.T) {
	// Arrange
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: sharedvars\nversion: 0.0.1\n",
		"inner.gb": `module inner;
export int depth = 0;
export func deepen(int n): void { depth = n; }
`,
		"state.gb": `module state;
import inner;
export any level = 0;
export func change(any n, int depth): void { level = n; inner.deepen(depth); }
export func look(): string { return "${level} ${inner.depth}"; }
`,
		"app.gb": `module app;
import async;
import async.channel as ch;
import http;
import io;
import state;
int own = 0;
string text = "a";
ch.Channel<int> started = ch.Channel<int>(0);
ch.Channel<int> go = ch.Channel<int>(0);
func look(): string { return "${own} ${text} ${state.look()}"; }
func handle(http.Request r): http.Response {
    own = own + 1;
    state.change("request", 9);
    if (r.path == "/hold") { started.send(1); go.recv(); }
    return http.response(async.await(async.run(func(): string { own += 10; return look(); })) as string);
}
func serve(bool share): void {
    let server = http.listen("127.0.0.1:0", handle, {"shareHandler": share});
    let url = "http://" + http.serverAddr(server);
    let held = async.run(func(): string { return http.get(url + "/hold").text(); });
    started.recv();
    io.println("held ${look()}");
    own = 50;
    go.send(1);
    io.println("reply ${async.await(held)}");
    io.println("next ${http.get(url).text()}");
    http.close(server);
    io.println("program ${look()}");
}
export func main(list<string> args): int {
    any captured = 0;
    let t = async.run(func(): any {
        own = 1; text += "b"; captured = "task"; state.change("task", 1);
        started.send(1);
        go.recv();
        return "${look()} ${captured}";
    });
    started.recv();
    io.println("during ${look()} ${captured}");
    own = 2; text = "c"; captured = [2]; state.change(2, 2);
    go.send(1);
    io.println("task ${async.await(t)}");
    serve(false);
    serve(true);
    return 0;
}
`,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		t.Helper()
		command := exec.Command(path, args...)
		command.Dir = dir
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	const want = `during 1 ab task 1 task
task 2 c 2 2 [2]
held 2 c 2 2
reply 13 c request 9
next 61 c request 9
program 50 c 2 2
held 51 c request 9
reply 60 c request 9
next 71 c request 9
program 71 c request 9
`

	// Act, Assert
	for _, args := range [][]string{{"--vm-strict", "app.gb"}, {"--vm-strict", "app.gb"}, {"--disable-vm", "app.gb"}} {
		if got := run(bin, args...); got != want {
			t.Fatalf("%v:\n%s\nwant:\n%s", args, got, want)
		}
	}
	out := filepath.Join(dir, "sharedvars")
	run(bin, "build", "--entry", "app", "--out", out, dir)
	if got := run(out); got != want {
		t.Fatalf("built binary:\n%s\nwant:\n%s", got, want)
	}
}
