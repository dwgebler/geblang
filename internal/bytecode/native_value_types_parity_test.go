package bytecode_test

import "testing"

func TestParityNativeValueTypes_NamedInAnnotations_MatchValues(t *testing.T) {
	// Arrange
	source := `import io;
import ndarray;
import ndarray as nd;
import dataframe;
import html;
import hnsw;
import random;

class Bundle {
    ndarray.NDArray arr;
    dataframe.DataFrame frame;
    func Bundle(nd.NDArray arr, dataframe.DataFrame frame) {
        this.arr = arr;
        this.frame = frame;
    }
}

func column(dataframe.DataFrame d, string name): dataframe.Series {
    return d.col(name);
}

func draw(random.Generator g): int {
    return random.intRange(g, 0, 10);
}

ndarray.NDArray a = ndarray.zeros([2]);
dataframe.DataFrame d = dataframe.fromRecords([{"x": 1}]);
html.Node n = html.parse("<p>hi</p>");
hnsw.HnswIndex h = hnsw.new("cosine", 2, 4);
random.Generator g = random.Generator(3);
list<nd.NDArray> arrays = [a];
Bundle b = Bundle(a, d);
io.println("${b.arr instanceof ndarray.NDArray} ${column(d, "x") instanceof dataframe.Series} ${n instanceof html.Node}");
io.println("${h instanceof hnsw.HnswIndex} ${draw(g) >= 0} ${typeof(g)} ${arrays instanceof list<ndarray.NDArray>}");
io.println("${a instanceof dataframe.DataFrame} ${d instanceof ndarray.NDArray}");
any wrong = d;
try {
    ndarray.NDArray bad = wrong;
} catch (TypeError e) {
    io.println("assign rejected");
}
try {
    arrays.push(wrong);
} catch (TypeError e) {
    io.println("push rejected");
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "true true true\ntrue true Generator true\nfalse false\nassign rejected\npush rejected\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
