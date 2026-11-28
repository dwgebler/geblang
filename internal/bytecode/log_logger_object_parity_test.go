package bytecode_test

import "testing"

func TestParityLogLoggerObject(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import log;
import streams;
let buffer = streams.memory();
let logger = log.toStream(buffer);
io.println(typeof(logger));
logger.info("one");
log.warn(logger, "two");
logger.close();
for (line in buffer.toString().trim().split("\n")) {
    io.println(line.contains("\"level\":\"info\"") || line.contains("\"level\":\"warn\""));
}
try { logger.info("late"); } catch (Error e) { io.println(e.message.contains("unknown logger handle")); }
`)
	want := "Logger\ntrue\ntrue\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("Logger object:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
