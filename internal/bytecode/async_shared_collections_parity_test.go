package bytecode_test

import "testing"

func TestAsyncSharedCollections_ConcurrentWrites_SameResultOnBothBackends(t *testing.T) {
	// Arrange
	source := `import async;
import io;

dict<string, int> d = {};
set<string> s = {};
list<any> tasks = [];
for (t in 0..<16) {
    int id = t;
    tasks.push(async.run(func(): void {
        for (i in 0..<400) {
            d["t${id}-${i}"] = i;
            s.add("t${id}-${i}");
            let found = d.get("t0-${i}") != null && s.contains("t0-${i}");
        }
    }));
}
for (task in tasks) {
    async.await(task);
}
io.println([d.length(), s.length()]);
`

	// Act
	ev, vm := parityOutputs(t, source)

	// Assert
	want := "[6400, 6400]\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
