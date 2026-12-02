package bytecode_test

import "testing"

func TestParityDatetimeFromUnixMillisRange(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import datetime;
let big = datetime.fromUnixMillis(9223372036854775807);
let small = datetime.fromUnixMillis(-9223372036854775807 - 1);
io.println([big.unix(), big.toUnixMillis(), small.unix(), small.toUnixMillis()]);
io.println([datetime.fromUnixMillis(9300000000000).toString(), datetime.fromUnixMillis(-1500).toString(), datetime.fromUnixMillis(-1).toUnixMillis()]);
io.println(datetime.fromUnixNanos(9223372036854775807).toUnixNanos());
`)
	want := "[9223372036854775, 9223372036854775807, -9223372036854776, -9223372036854775808]\n[\"2264-09-14T21:20:00Z\", \"1969-12-31T23:59:58.5Z\", -1]\n9223372036854775807\n"
	if ev != want || vm != want {
		t.Fatalf("fromUnixMillis range:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
