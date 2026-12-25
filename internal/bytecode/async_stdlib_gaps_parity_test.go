package bytecode_test

import "testing"

func TestParityTasksParallelSettlesWhatEachFunctionReturns(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import async.tasks as tasks;
async func dbl(int x): int { await async.sleep(2); return x * 2; }
async func nested(): any { return dbl(4); }
func plain(): any { return dbl(5); }
func value(): int { return 7; }
class Work {
    int n;
    func Work(int n) { this.n = n; }
    async func run(): int { await async.sleep(1); return this.n; }
    static async func make(): int { await async.sleep(1); return 9; }
}
async func boom(): int { await async.sleep(1); throw ValueError("boom"); }
io.println(tasks.parallel([plain, nested, value, Work(3).run, Work.make, async func(): int { return 11; }]));
io.println(tasks.parallel({"a": plain, "b": nested, "c": value}));
io.println(tasks.parallel([]));
try {
    tasks.parallel([value, func(): any { return boom(); }]);
    io.println("no error");
} catch (ValueError e) {
    io.println("threw " + e.message);
}
`)
	want := "[10, 8, 7, 3, 9, 11]\n{\"a\": 10, \"b\": 8, \"c\": 7}\n[]\nthrew boom\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityHnswFilteredSearchWaitsForAnAsyncPredicate(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import vectorstore;
let h = vectorstore.HnswVectorStore();
h.add("a", [1.0f, 0.0f], {"k": 1});
h.add("b", [0.0f, 1.0f], {"k": 2});
async func onlyA(any id, any vec, any meta): bool { await async.sleep(1); return id == "a"; }
func plainOnlyB(any id, any vec, any meta): any { return async.run(func(): bool { return id == "b"; }); }
for (keep in [onlyA, plainOnlyB]) {
    list<string> ids = [];
    for (hit in h.filteredSearch([1.0f, 0.0f], 5, keep)) {
        ids.push(hit.record.id);
    }
    io.println(ids);
}
`)
	want := "[\"a\"]\n[\"b\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityStreamWrappersWaitForAsyncFlushAndClose(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import streams;
class Sink {
    list<string> events = [];
    string failOn;
    func Sink(string failOn = "") { this.failOn = failOn; }
    func __write(string data): int { this.events.push("write " + data); return data.byteLength(); }
    func __read(int n): string { return ""; }
    async func flush(): void {
        await async.sleep(2);
        if (this.failOn == "flush") { throw IOError("flush failed"); }
        this.events.push("flushed");
    }
    async func __close(): void {
        await async.sleep(2);
        if (this.failOn == "close") { throw IOError("close failed"); }
        this.events.push("closed");
    }
}
let sink = Sink();
let buffered = streams.buffer(sink, 64);
buffered.write("ab");
buffered.flush();
io.println(sink.events);
buffered.close();
io.println(sink.events);
let teeSink = Sink();
let tee = streams.tee(streams.memory("xy"), teeSink);
tee.read(8);
tee.close();
io.println(teeSink.events);
for (failOn in ["flush", "close"]) {
    try {
        streams.buffer(Sink(failOn), 64).close();
        io.println("no error");
    } catch (IOError e) {
        io.println("threw " + e.message);
    }
}
`)
	want := "[\"write ab\", \"flushed\"]\n[\"write ab\", \"flushed\", \"flushed\", \"closed\"]\n[\"write xy\", \"flushed\", \"closed\"]\nthrew flush failed\nthrew close failed\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityStdlibContractsWaitForAsyncImplementations(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import async.rate as rate;
import rag;
import vectorstore as vs;
import web.auth as auth;
class Embedder implements rag.Embedder {
    async func embed(string text): list<any> { await async.sleep(1); return [1.0f, 0.0f]; }
}
class Vectors extends vs.MemoryVectorStore {
    async func add(string id, list<any> vector, dict<string, any> metadata): void {
        await async.sleep(1);
        if (id == "bad#0") { throw IOError("store down"); }
        parent.add(id, vector, metadata);
    }
}
class Sessions {
    async func load(dict<string, any> request): dict<string, any> { await async.sleep(1); return {"user": {"id": "ada"}}; }
}
let store = Vectors();
rag.index(store, Embedder(), "d", "text", {}, {});
io.println(store.count());
io.println(rag.retrieve(store, Embedder(), "q", 1)[0].record.id);
try { rag.index(store, Embedder(), "bad", "text", {}, {}); io.println("no error"); } catch (IOError e) { io.println(e.message); }
io.println(auth.currentUser(Sessions(), {}));
io.println(rate.throttle(async func(int n): int { await async.sleep(1); return n * 2; }, 1000)(4));
`)
	want := "1\nd#0\nstore down\n{\"id\": \"ada\"}\n8\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityAsyncCallOfABoundMethodFindsTheBodyThatRuns(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import async;
import sys;
interface Store { func get(int n): any; }
func twice(func inner): func { return async func(int n): any { return (inner(n) as int) * 2; }; }
class Plain implements Store { func get(int n): any { return n; } }
class Slow extends Plain { async func get(int n): any { await async.sleep(1); return [n, sys.goroutineId() == home]; } }
class Inherits extends Slow {}
class Passes implements Store { func get(int n): any { return Slow().get(n); } }
class Marked implements Store { @twice func get(int n): any { return n; } }
class Many implements Store {
    func get(int n): any { return n; }
    async func get(string s): any { await async.sleep(1); return s; }
}
int home = sys.goroutineId();
for (Store s in [Plain(), Slow(), Inherits(), Marked(), Many()]) {
    io.println(async.call(s.get, 3));
}
io.println((async.call(Passes().get, 3) as list<any>)[0]);
io.println(async.call(Many().get, "x"));
`)
	want := "3\n[3, true]\n[3, true]\n6\n3\n3\nx\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
