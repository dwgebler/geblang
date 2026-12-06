package bytecode_test

import "testing"

const programCellWritesDuringRequests = `import io;
import http;
import async;
func makeState(): list {
    int n = 0;
    let items = [];
    let handler = func(dict<string, any> req): dict<string, any> {
        n = n + 1;
        items.push(-1);
        return {"status": 200, "body": "${n > 0} ${items.length() > 0}", "headers": {}};
    };
    func bump(int i): void {
        n = n + 1;
        n += 2;
        n++;
        items.push(i);
    }
    func steps(int count): generator<int> {
        for (int i in range(count)) {
            n += 1;
            items.push(i);
            yield i;
        }
    }
    func read(): string {
        return "${n} ${items.length()} ${items.contains(-1)}";
    }
    return [handler, bump, steps, read];
}
func fire(string base): list {
    let out = [];
    for (int i in range(15)) {
        out.push(async.run(() => http.get(base + "/").text()));
    }
    return out;
}
let state = makeState();
let bump = state[1];
let server = http.listen("127.0.0.1:0", state[0]);
let tasks = fire("http://" + http.serverAddr(server));
let side = async.run(() => {
    for (int i in range(199)) {
        bump(i);
    }
    return 0;
});
side.await();
for (int i in range(199)) {
    bump(i);
}
for (int v in state[2](99)) {
    bump(v);
}
let all = async.all(tasks).await();
http.close(server);
io.println(all.filter((string s) => s == "true true").length());
io.println(state[3]());
`

func TestParityProgramCapturedCellWritesWhileServingIsolatedRequests(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, programCellWritesDuringRequests)
	want := "16\n2100 600 false\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
