package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const channelOrderDonor = `module chanorderdonor;
import async.channel as ch;
export func drain(ch.Channel<int> c): list<int> {
    list<int> got = [];
    for (m in c) { got.push(m as int); }
    return got;
}
`

func TestParityUnrelatedCancellationKeepsChannelOrder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "chanorderdonor.gb"), []byte(channelOrderDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import async.atomic as atomic;
import async.channel as ch;
import chanorderdonor;

let stop = atomic.AtomicBool(false);
let canceller = async.run(func(): void {
    while (!stop.load()) {
        let other = async.run(func(): void {});
        other.cancel();
    }
});
for (int buffer in [0, 1, 8]) {
    let c = ch.Channel<int>(buffer);
    let received = async.run(func(): list<int> { return chanorderdonor.drain(c); });
    for (int i in range(1, 1000)) { c.send(i); }
    c.close();
    int expected = 1;
    string result = "in order";
    for (int got in await received) {
        if (got != expected) { result = "out of order"; }
        expected += 1;
    }
    io.println("${buffer}: ${expected - 1} ${result}");
}
stop.store(true);
await canceller;
`)
	want := "0: 1000 in order\n1: 1000 in order\n8: 1000 in order\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
