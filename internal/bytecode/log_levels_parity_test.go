package bytecode_test

import "testing"

func TestParityLoggerLevelsAndPathString(t *testing.T) {
	t.Setenv("GEBLANG_LOG_LEVEL", "error")
	ev, vm := parityOutputsStdlib(t, `import io;
import log;
import pathlib;
class Collect {
    list<string> seen = [];
    func handle(string level, string message, dict<string, any> fields): void { this.seen.push(level); }
}
let handler = Collect();
log.Logger logger = log.custom(handler, {"level": "info"});
logger.debug("d");
logger.info("i");
logger.setLevel("error");
logger.warn("w");
logger.error("e");
let captured = io.captureStderr();
log.warn("filtered");
log.error("kept");
let text = io.toString(captured);
io.close(captured);
io.println([handler.seen, logger.level(), "${pathlib.Path("a//b")}", text.contains("filtered"), text.contains("kept")]);
`)
	want := "[[\"info\", \"error\"], \"error\", \"a/b\", false, true]\n"
	if ev != want || vm != want {
		t.Fatalf("logger levels:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
