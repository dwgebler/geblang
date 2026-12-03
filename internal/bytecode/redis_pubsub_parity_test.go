package bytecode_test

import (
	"os"
	"testing"
)

func TestParityRedisSubscription(t *testing.T) {
	addr := fakeRedis(t)
	src := `import io;
import redis;
let c = redis.connect("` + addr + `");
let sub = c.subscribe("a", "b");
sub.psubscribe("news.*");
io.println(sub.count());
try { c.ping(); } catch (RuntimeError e) { io.println(e.message); }
for (i in 0..2) {
    let m = sub.next(1000) as dict<string, any>;
    io.println("${m["channel"]} ${m["pattern"]} ${m["message"]}");
}
io.println(sub.next(50));
sub.close();
io.println(c.ping());
let again = c.subscribe("z");
again.unsubscribe();
for (m in again) { io.println("iter ${m["message"]}"); }
again.close();
io.println(c.ping());
let third = c.subscribe("q", "r");
list<string> got = [];
third.consumeUntil(func(dict<string, any> m): void { got.push(m["message"] as string); }, func(): bool { return got.length() >= 2; });
io.println(got);
third.close();
c.close();
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	want := "3\n" +
		"redis: connection is in pub/sub mode; close the Subscription or use another Client for commands\n" +
		"a null hello a\nb null hello b\nnews.uk news.* hi\nnull\ntrue\niter hello z\ntrue\n[\"hello q\", \"hello r\"]\n"
	if ev != want {
		t.Fatalf("got %q, want %q", ev, want)
	}
}

// TestParityRedisLivePubSub is gated on GEBLANG_REDIS_TEST_ADDR=host:port.
func TestParityRedisLivePubSub(t *testing.T) {
	addr := os.Getenv("GEBLANG_REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set GEBLANG_REDIS_TEST_ADDR=host:port to run")
	}
	src := `import io;
import redis;
let s = redis.connect("` + addr + `");
let p = redis.connect("` + addr + `");
let sub = s.subscribe("parity:ps");
io.println(p.publish("parity:ps", "one"));
let m = sub.next(2000) as dict<string, any>;
io.println("${m["channel"]} ${m["message"]}");
sub.close();
io.println(s.ping());
s.close();
p.close();
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	if ev != "1\nparity:ps one\ntrue\n" {
		t.Fatalf("got %q", ev)
	}
}
