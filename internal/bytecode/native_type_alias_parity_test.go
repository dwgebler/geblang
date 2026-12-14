package bytecode_test

import "testing"

func TestParityNativeTypeAlias_AliasedQualifiedTypes_MatchValues(t *testing.T) {
	// Arrange
	source := `import io;
import datetime as dt;
import errors as ex;

class Holder {
    dt.Instant at;
    func Holder(dt.Instant at) {
        this.at = at;
    }
}

func last(list<dt.Instant> xs): dt.Instant {
    return xs[xs.length() - 1];
}

dt.Instant now = dt.nowInstant();
?dt.Instant maybe = now;
dict<string, dt.Instant> byName = {"now": now};
list<dt.Instant> typed = [now];
typed.push(now);
io.println("${Holder(now).at == now} ${last(typed) == now} ${maybe == now}");
io.println("${[now] instanceof list<dt.Instant>} ${byName instanceof dict<string, dt.Instant>} ${typed instanceof list<dt.Instant>}");
io.println("${now instanceof dt.Instant} ${now instanceof dt.Duration}");
try {
    throw ValueError("x");
} catch (Error e) {
    ex.StackTrace stack = e.stackTrace();
    list<ex.Frame> frames = stack.frames();
    io.println("${stack.length() == frames.length()} ${frames instanceof list<ex.Frame>} ${stack instanceof ex.Frame}");
}
any duration = dt.Duration(1);
try {
    typed.push(duration);
} catch (TypeError e) {
    io.println("push rejected");
}
try {
    Holder(duration);
} catch (TypeError e) {
    io.println("ctor rejected");
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "true true true\ntrue true true\ntrue false\ntrue true false\npush rejected\nctor rejected\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
