package bytecode_test

import (
	"fmt"
	goruntime "runtime"
	"testing"
)

const jsonlDripSource = `import io;
import bytes;
import jsonl;
class Drip {
    bytes data; int pos; int size;
    func Drip(string text, int size) { this.data = bytes.fromString(text); this.pos = 0; this.size = size; }
    func readBytes(int n): bytes {
        int end = this.pos + this.size;
        if (end > this.data.length()) { end = this.data.length(); }
        bytes out = this.data.slice(this.pos, end);
        this.pos = end;
        return out;
    }
}
`

func TestJSONLReader_LineInOneByteReads_AllocatesLinearly(t *testing.T) {
	// Arrange
	allocated := func(length int) uint64 {
		src := jsonlDripSource + fmt.Sprintf(`
let r = jsonl.reader(Drip("\"" + "a".repeat(%d) + "\"\n", 1));
io.println((r.next() as string).length());
`, length)
		var before, after goruntime.MemStats
		goruntime.ReadMemStats(&before)
		ev, vm := parityOutputsStdlib(t, src)
		goruntime.ReadMemStats(&after)
		if want := fmt.Sprintf("%d\n", length); ev != want || vm != want {
			t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
		}
		return after.TotalAlloc - before.TotalAlloc
	}

	// Act
	base, single, double := allocated(1), allocated(40000), allocated(80000)

	// Assert
	if ratio := float64(double-base) / float64(single-base); ratio > 2.5 {
		t.Fatalf("twice the line allocates %.1f times as much", ratio)
	}
}

func TestJSONLReader_SmallReads_MatchWholeReadsOnBothBackends(t *testing.T) {
	src := jsonlDripSource + `
string text = "{\"a\": 1}\r\n\n[1,2]\n\"" + "z".repeat(600) + "\"\n9223372036854775808";
for (size in [1, 2, 3, 255, 256, 257, 4096]) {
    let r = jsonl.reader(Drip(text, size), {"skipBlank": true, "maxLineBytes": 602});
    list<string> out = [];
    while (r.hasNext()) {
        let v = r.next();
        out.push(typeof(v) == "string" ? "${v.length()}" : "${v}");
    }
    io.println(out.join(" "));
    let limited = jsonl.reader(Drip(text, size), {"skipBlank": true, "maxLineBytes": 600});
    int seen = 0;
    for (attempt in 0..5) {
        try {
            while (limited.hasNext()) { limited.next(); seen = seen + 1; }
        } catch (ParseError e) {
            if (attempt == 5) { io.println("${seen} ${e.message}"); }
        }
    }
    let edge = jsonl.reader(Drip("\"" + "z".repeat(3) + "\"\r\n1", size), {"maxLineBytes": 5});
    io.println("${edge.next()} ${edge.next()} ${edge.hasNext()}");
}
`
	want := ""
	for range 7 {
		want += "{\"a\": 1} [1, 2] 600 9223372036854775808\n2 jsonl line 4: exceeds maxLineBytes\nzzz 1 false\n"
	}

	ev, vm := parityOutputsStdlib(t, src)

	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
