package bytecode_test

import "testing"

func TestParityTickerStops(t *testing.T) {
	// Arrange
	source := `import time.scheduler as sched;
import async;
import io;
import store;

let fired = store.Store();
let ticker = sched.Ticker(20, func(): void { fired.incr("n"); });
int waited = 0;
while (((fired.get("n") ?? 0) as int) < 2 && waited < 5000) {
    async.await(async.sleep(10));
    waited = waited + 10;
}
ticker.stop();
int ticks = ticker.ticks();
int atStop = (fired.get("n") ?? 0) as int;
async.await(async.sleep(60));
io.println(ticks >= 2);
io.println(atStop == ticks);
io.println(((fired.get("n") ?? 0) as int) == atStop);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "true\ntrue\ntrue\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
