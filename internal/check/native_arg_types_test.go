package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestCheckRejectsMistypedNativeArguments(t *testing.T) {
	file := filepath.Join(t.TempDir(), "natives.gb")
	source := `import io;
import io as out;
import math;
import net;
import http;
import collections;
string label = "x";
io.readText(5);
math.sqrt(label);
out.stdoutWrite([1]);
io.writeText(path: 3, text: "t");
func later(): void { defer io.readText(false); }
any loose = 5;
io.readText(loose);
math.sqrt(16);
math.sqrt(2.5);
net.joinHostPort("h", "80");
http.response({"status": 200, "body": "ok"});
collections.sorted([2, 1], null);
math.sum({1, 2});
`
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	got := map[int]string{}
	for _, d := range diags {
		if strings.Contains(d.Message, "for parameter '") {
			got[d.Line] += d.Message
		}
	}
	want := map[int]string{
		8:  "io.readText expects string for parameter 'path', got int",
		9:  "math.sqrt expects number for parameter 'value', got string",
		10: "out.stdoutWrite expects string for parameter 'text', got list<int>",
		11: "io.writeText expects string for parameter 'path', got int",
		12: "io.readText expects string for parameter 'path', got bool",
	}
	for line, msg := range want {
		if got[line] != msg {
			t.Errorf("line %d: want %q, got %q", line, msg, got[line])
		}
	}
	for line, msg := range got {
		if _, expected := want[line]; !expected {
			t.Errorf("line %d flagged unexpectedly: %q", line, msg)
		}
	}
}
