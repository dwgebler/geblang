package bytecode_test

import "testing"

func TestParityLogCustomWaitsForAnAsyncHandler(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import log;
class Slow implements log.LogInterface {
    list<string> seen = [];
    async func handle(string level, string message, dict<string, any> fields): void {
        await async.sleep(2);
        this.seen.push(level + ":" + message);
    }
}
class Inherits extends Slow {}
class Failing implements log.LogInterface {
    async func handle(string level, string message, dict<string, any> fields): void {
        await async.sleep(1);
        throw ValueError("sink down");
    }
}
class ReturnsTask {
    Slow inner = Slow();
    func handle(string level, string message, dict<string, any> fields): any {
        return this.inner.handle(level, message, fields);
    }
}
let slow = Slow();
let logger = log.custom(slow);
log.info(logger, "function");
logger.warn("method");
io.println(slow.seen);
let child = Inherits();
log.custom(child).error("inherited");
io.println(child.seen);
let plain = ReturnsTask();
log.custom(plain).info("returned task");
io.println(plain.inner.seen);
try {
    log.info(log.custom(Failing()), "x");
    io.println("no error");
} catch (ValueError e) {
    io.println("threw " + e.message);
}
try {
    log.custom(Failing()).debug("below the level");
    log.custom(Failing(), {"level": "debug"}).debug("x");
    io.println("no error");
} catch (ValueError e) {
    io.println("threw " + e.message);
}
`)
	want := "[\"info:function\", \"warn:method\"]\n[\"error:inherited\"]\n[\"info:returned task\"]\nthrew sink down\nthrew sink down\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
