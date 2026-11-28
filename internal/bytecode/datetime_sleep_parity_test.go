package bytecode_test

import "testing"

func TestParityDatetimeSleepCompilesForVM(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import datetime;
func pause(): void { datetime.sleep(1); }
class Waiter { func wait(): void { datetime.sleep(1); } }
datetime.sleep(1);
pause();
Waiter().wait();
io.println("slept");
`)
	if ev != "slept\n" || vm != "slept\n" {
		t.Fatalf("datetime.sleep parity:\nevaluator: %q\nvm: %q", ev, vm)
	}
}
