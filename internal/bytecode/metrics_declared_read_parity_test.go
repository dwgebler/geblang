package bytecode_test

import "testing"

func TestParityMetricsGet_DeclaredMetrics_ReadRegistryValues(t *testing.T) {
	// Arrange
	source := `import io;
import metrics;

class Recorder {
    func hit(string path): float {
        return metrics.inc("dr_hits", 1, {"path": path});
    }
}

metrics.counter("dr_plain", {});
metrics.inc("dr_plain", 3);
metrics.gauge("dr_gauge", {});
metrics.set("dr_gauge", 7);
metrics.counter("dr_hits", {"labels": ["path"]});
Recorder r = Recorder();
r.hit("/a");
r.hit("/a");
r.hit("/b");
metrics.histogram("dr_hist", {"labels": ["path"]});
metrics.observe("dr_hist", 0.5f, {"path": "/a"});
metrics.observe("dr_hist", 0.2f, {"path": "/b"});
metrics.inc("dr_legacy");
let read = metrics.get;
io.println("${metrics.get("dr_plain")} ${metrics.get("dr_gauge")} ${read("dr_hits")}");
io.println("${metrics.get("dr_hits", {"path": "/a"})} ${metrics.get("dr_hits", {"path": "/z"})}");
io.println("${metrics.get("dr_hist")} ${metrics.get("dr_hist", {"path": "/b"})} ${metrics.get("dr_legacy")}");
io.println(metrics.snapshot());
metrics.reset("dr_hits");
io.println(metrics.get("dr_hits"));
metrics.reset();
io.println(metrics.snapshot());
metrics.inc("dr_hits", 1, {"path": "/c"});
io.println(metrics.get("dr_hits"));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "3 7 3\n2 0\n2 1 1\n" +
		"{\"dr_gauge\": 7, \"dr_hist\": 2, \"dr_hits\": 3, \"dr_legacy\": 1, \"dr_plain\": 3}\n" +
		"0\n{\"dr_gauge\": 0, \"dr_hist\": 0, \"dr_hits\": 0, \"dr_plain\": 0}\n1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
