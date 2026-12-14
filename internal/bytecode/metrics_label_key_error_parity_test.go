package bytecode_test

import "testing"

func TestParityMetricsLabels_UndeclaredKey_NamesUserKey(t *testing.T) {
	// Arrange
	source := `import io;
import metrics;

metrics.counter("lk_c", {"labels": ["k"]});
metrics.gauge("lk_g", {"labels": ["k"]});
metrics.histogram("lk_h", {"labels": ["k"]});
let attempts = [
    func(): void { metrics.inc("lk_c", 1, {"nope": "x"}); },
    func(): void { metrics.set("lk_g", 1, {"nope": "x"}); },
    func(): void { metrics.observe("lk_h", 1.0f, {"nope": "x"}); },
    func(): void { metrics.get("lk_c", {"nope": "x"}); },
    func(): void { metrics.inc("lk_c", 1, {1: "x"}); },
];
for (any attempt in attempts) {
    try {
        attempt();
    } catch (Error e) {
        io.println(e.message);
    }
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "metrics.inc: undeclared label key \"nope\"\n" +
		"metrics.set: undeclared label key \"nope\"\n" +
		"metrics.observe: undeclared label key \"nope\"\n" +
		"metrics.get: undeclared label key \"nope\"\n" +
		"metrics.inc: undeclared label key 1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
