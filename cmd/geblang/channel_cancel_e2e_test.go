package main

import (
	"path/filepath"
	"testing"
)

const channelCancelProgram = `module main;
import io;
import async;
import async.channel as ch;
import async.sync as sync;
import chandonor;

export func main(list<string> args): int {
    let empty = ch.Channel<int>(0);
    let full = ch.Channel<int>(1);
    full.send(1);
    let started = sync.WaitGroup();
    started.add(2);
    let a = async.run(func(): string {
        started.done();
        try { chandonor.take(empty); } catch (CancelledError e) { return "recv cancelled"; }
        return "recv";
    });
    let b = async.run(func(): string {
        started.done();
        try { full.send(2); } catch (CancelledError e) { return "send cancelled"; }
        return "send";
    });
    started.wait();
    a.cancel();
    b.cancel();
    io.println(a.cancelled && b.cancelled);
    io.println("${full.tryRecv()} ${full.tryRecv()} ${empty.trySend(3)}");
    return 0;
}
`

const channelCancelDonorModule = `module chandonor;
import async.channel as ch;
export func take(ch.Channel<int> c): ?int { return c.recv(); }
`

func TestChannelCancelAcrossLanes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, channelCancelProgram, map[string]string{"chandonor.gb": channelCancelDonorModule})
	exitLanes(t, bin, dir, app, filepath.Join(dir, "main.gb"), []string{"x"}, 0, "true\n1 null false")
}
