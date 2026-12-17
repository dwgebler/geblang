package bytecode_test

import "testing"

func TestAsyncSharedLists_TasksAndSharedServerMutateWhileMainReads_SameResultOnBothBackends(t *testing.T) {
	// Arrange
	source := `import async;
import http;
import io;
import json;
import math;

class Journal {
    list<int> entries = [];
}

func sum(list<int> values): int {
    int total = 0;
    for (v in values) {
        total += v;
    }
    return total;
}
func count(int ...values): int {
    return values.length();
}

let journal = Journal();
list<int> queue = [];
list<any> tasks = [];
for (t in 0..<8) {
    int id = t;
    tasks.push(async.run(func(): void {
        for (i in 0..<300) {
            journal.entries.push(id * 1000 + i);
            queue.push(i);
            queue.unshift(i);
            queue.reverse();
            let first = queue.takeFirst();
            queue.pop();
        }
    }));
}
int checks = 0;
for (int r = 0; r < 20000 && journal.entries.length() < 2400; r += 1) {
    for (entry in journal.entries) {
        checks += 0;
    }
    let n = journal.entries.length();
    if (n > 0 && journal.entries[n - 1] >= 0 && journal.entries.get(0) != null) {
        checks += 1;
    }
    let found = journal.entries.contains(-1) || -1 in journal.entries;
    let head = journal.entries[0..<0];
    let doubled = journal.entries.map(func(int v): int { return v * 2; });
    let shown = "${journal.entries.copy() == journal.entries.slice(0, 0)}";
    let rendered = "${journal.entries}".length() + json.stringify(journal.entries).length();
    let joined = [...journal.entries, ...journal.entries].length() + journal.entries.concat(journal.entries).length();
    let total = sum(journal.entries) + math.sum(journal.entries) + count(...journal.entries);
    let frozen = journal.entries.deepCopy().length() + journal.entries.sorted().length() + journal.entries.reversed().length();
    let folded = journal.entries.reduce(func(int acc, int v): int { return acc + v; }, 0);
    let kept = journal.entries.filter(func(int v): bool { return v % 2 == 0; }).zip(journal.entries).length();
    let typed = (journal.entries as list<int>).isEmpty() || journal.entries instanceof list<int>;
    journal.entries.sort();
}
for (task in tasks) {
    async.await(task);
}

list<string> paths = [];
let server = http.listen("127.0.0.1:0", func(Request req): Response {
    paths.push(req.path);
    return http.response("ok");
}, {"shareHandler": true});
string base = "http://" + http.serverAddr(server);
list<any> calls = [];
for (t in 0..<4) {
    int id = t;
    calls.push(async.run(func(): void {
        for (i in 0..<10) {
            http.get("${base}/p${id}-${i}").text();
        }
    }));
}
bool sawStray = false;
for (int r = 0; r < 2000000 && paths.length() < 40; r += 1) {
    for (path in paths) {
        sawStray = sawStray || !path.startsWith("/p");
    }
}
for (call in calls) {
    async.await(call);
}
http.close(server);

journal.entries.sort();
paths.sort();
io.println([journal.entries.length(), journal.entries[0], journal.entries[2399], journal.entries.unique().length()]);
io.println([queue.length(), paths.length(), paths.unique().length()]);
io.println("${paths[0]} ${paths[39]} ${sawStray}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "[2400, 0, 7299, 2400]\n[0, 40, 40]\n/p0-0 /p3-9 false\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
