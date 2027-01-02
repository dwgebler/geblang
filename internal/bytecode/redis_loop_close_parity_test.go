package bytecode_test

import "testing"

func TestParityLoopEndsTheRedisSubscriptionItOpens(t *testing.T) {
	// Arrange
	addr, waiter := closeCountingServer(t, serveFakeRedis)
	source := connectionSetup(addr, waiter) + `
import redis;
from redis import connect;

func first(redis.Client c): string { for (m in c.subscribe("r")) { return m["message"] as string; } return ""; }

for (m in redis.connect(A).subscribe("x")) { io.println(m["message"]); break; }
for (m in connect(A).psubscribe("n.*")) { io.println(m["message"]); break; }
try { for (m in redis.connect(A).subscribe("x")) { throw ValueError("body"); } } catch (ValueError e) { io.println(e.message); }
try { for (m in redis.connect(A).subscribe()) { } } catch (ValueError e) { io.println(e.message); }
waitClosed(4);

let c = redis.connect(A);
for (m in c.subscribe("a", "b")) { io.println(m["message"]); break; }
io.println(c.ping());
for (m in c.subscribe("late")) { break; }
io.println(c.ping());
for (m in c.psubscribe("n.*")) { io.println(m["message"]); break; }
io.println(first(c));
try { for (m in c.subscribe("x")) { throw ValueError("kept body"); } } catch (ValueError e) { io.println(e.message); }
io.println([m["message"] for m in c.subscribe("only") if (stop())].length());
func stop(): bool { c.subscription.unsubscribe(); return true; }
io.println("${c.ping()} ${c.closed}");
let sub = c.subscribe("k", "l");
for (m in sub) { break; }
io.println("${sub.next(5000)["message"]} ${sub.isClosed()}");
sub.close();
io.println(c.ping());
c.close();
waitClosed(1);
`
	want := "hello x\nhi\nbody\nredis: subscribe needs at least one name\nclosed\nhello a\ntrue\ntrue\nhi\nhello r\nkept body\n1\ntrue false\nhello l false\ntrue\nclosed\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityLoopsInASubscriptionsArgumentsCloseOnlyTheirOwn(t *testing.T) {
	// Arrange
	files := openFileSetup(t)
	addr, waiter := closeCountingServer(t, serveFakeRedis)
	source := files + connectionSetup(addr, waiter)[len("import io;\n"):] + `
import db;
import redis;

const Q = "select 'q' as name union select 'r'";
let conn = db.Connection({"driver": "sqlite", "dsn": "file:loop_arguments?mode=memory&cache=shared", "maxOpenConns": 20});
func name(list<any> parts): string { return "${parts.length()} ${held()} ${conn.stats()["inUse"]}"; }
func early(): string { for (l in file.open(P)) { return l as string; } return ""; }
bool yes = held() == 0;

for (m in redis.connect(A).subscribe(name([l for l in file.open(P)]))) { show(m["message"] as string); break; }
for (m in redis.connect(A).subscribe(name([n for n in [1, 2]]))) { show(m["message"] as string); break; }
for (m in redis.connect(A).subscribe(name([r for r in conn.query(Q)]))) { show(m["message"] as string); break; }
for (m in redis.connect(A).subscribe(yes ? name([l for l in file.open(P).readLines()]) : "no")) { show(m["message"] as string); break; }
for (m in redis.connect(A).subscribe((func(): string { for (l in file.open(P)) { return l as string; } return ""; })())) { show(m["message"] as string); break; }
for (m in redis.connect(A).subscribe(early())) { show(m["message"] as string); break; }
waitClosed(6);
conn.close();
`
	want := "hello 3 0 0 0\nhello 2 0 0 0\nhello 2 0 0 0\nhello 3 0 0 0\nhello one 0\nhello one 0\nclosed\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
