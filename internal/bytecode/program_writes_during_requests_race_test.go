package bytecode_test

import "testing"

const programWritesDuringRequests = `import io;
import http;
import async;
import reflect;
class Box {
    int n = 0;
    list<int> items = [];
    func Box() {}
}
let log = [0, 0];
let sideLog = [];
let sideSeen = {0};
let counts = {"a": 0};
let seen = {1};
let box = Box();
let grid = [[0, 0], [0, 0]];
func handler(dict<string, any> req): dict<string, any> {
    log.push(-1);
    counts["a"] = 1;
    box.n = box.n + 1;
    return {"status": 200, "body": "${log.length() >= 0} ${counts.length() > 0} ${seen.length() + sideSeen.length() > 0} ${box.items.length() + sideLog.length() >= 0} ${grid.length()}", "headers": {}};
}
func fire(string base): list {
    let out = [];
    for (int i in range(15)) {
        out.push(async.run(() => http.get(base + "/").text()));
    }
    return out;
}
func steps(int n): generator<int> {
    for (int i in range(n)) {
        box.items.push(i);
        counts["g"] = i;
        yield i;
    }
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
let tasks = fire(base);
let side = async.run(() => {
    for (int i in range(300)) {
        sideLog.push(i);
        sideSeen.add(i);
    }
    return 0;
});
for (int i in range(300)) {
    log.push(i);
    if (i % 3 == 0) {
        log.pop();
    }
    log.set(0, i);
    log[1] = i;
    counts["k${i % 7}"] = i;
    counts.delete("k${(i + 3) % 7}");
    seen.add(i);
    seen.remove(i - 1);
    box.n = i;
    box.items.push(i);
    reflect.setField(box, "n", i);
    grid[i % 2][1] = i;
    if (i % 50 == 0) {
        log.sort();
        log.reverse();
        log.prepend(i);
    }
}
for (int v in steps(100)) {
    log.push(v);
}
side.await();
let all = async.all(tasks).await();
http.close(server);
io.println(all.filter((string s) => s == "true true true true 2").length());
io.println("${box.n} ${box.items.length()} ${counts["g"]} ${grid[1][1]}");
`

func TestParityProgramInPlaceWritesWhileServingIsolatedRequests(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, programWritesDuringRequests)
	want := "16\n300 402 100 299\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
