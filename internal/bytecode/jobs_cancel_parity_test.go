package bytecode_test

import "testing"

func TestParityJobsCancel(t *testing.T) {
	const source = `
import async;
import async.channel as channel;
import db;
import io;
import jobs;

let conn = db.Connection("sqlite", ":memory:");
let queue = jobs.Queue(conn, {"namespace": "cancel"});
let started = channel.Channel<bool>(1);
queue.register("work", func(jobs.Job job): void {
    started.send(true);
    while (true) {
        job.throwIfCancelled();
        async.await(async.sleep(1));
    }
});
let waiting = queue.enqueue("work", {});
let tx = conn.begin();
io.println(queue.cancelIn(tx, waiting));
tx.rollback();
io.println(queue.get(waiting)?.status);
io.println(queue.cancel(waiting));
io.println(queue.cancel(waiting));
let running = queue.enqueue("work", {});
let handle = jobs.Worker(queue, {"drainOnce": true, "heartbeatMs": 5}).start();
started.recv();
io.println(queue.cancel(running));
let result = handle.wait(10000);
io.println("${result.started} ${result.cancelled} ${result.failed} ${result.retry}");
io.println(queue.get(running)?.status);
io.println(queue.stats().cancelled);
conn.close();
`
	const want = "true\npending\ntrue\nfalse\ntrue\n1 1 0 0\ncancelled\n2\n"
	ev, vm := parityOutputsStdlib(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
