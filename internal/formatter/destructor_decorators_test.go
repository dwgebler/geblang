package formatter_test

import "testing"

func TestFormatKeepsDestructorDecorators(t *testing.T) {
	src := "class R {\n    int n = 0;\n\n    /** Cleanup. */\n    @trace(\"r\")\n    @audit\n    func ~R() {\n        io.println(\"bye\");\n    }\n\n    func use(): void {}\n}\n"
	got := roundtrip(t, src)
	parseOK(t, got)
	if got != src {
		t.Fatalf("got:\n%q\nwant:\n%q", got, src)
	}
	if again := roundtrip(t, got); again != got {
		t.Fatalf("not idempotent:\n%q", again)
	}
}
