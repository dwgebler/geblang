package bytecode_test

import "testing"

func TestParityDatetimeSubsecondValues(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import datetime;
let a = datetime.Instant("2026-01-31T10:20:30.123Z");
let b = datetime.fromUnixMillis(1769854830500);
let span = a.diff(b);
io.println([a.toString(), a.toUnixMillis(), a.unix(), "${[b]}", span.toString(), span.inMillis(), a.add(span) == b]);
io.println([datetime.fromUnixNanos(-1500000000).toString(), datetime.Instant(100).toString(), span.toDict()]);
`)
	want := "[\"2026-01-31T10:20:30.123Z\", 1769854830123, 1769854830, \"[<datetime.Instant 1769854830.5>]\", \"0.377s\", 377, true]\n[\"1969-12-31T23:59:58.5Z\", \"1970-01-01T00:01:40Z\", {\"days\": 0, \"hours\": 0, \"minutes\": 0, \"nanos\": 377000000, \"seconds\": 0}]\n"
	if ev != want || vm != want {
		t.Fatalf("datetime sub-second:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
