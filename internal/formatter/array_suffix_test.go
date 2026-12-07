package formatter_test

import "testing"

func TestFormatKeepsEveryArraySuffix(t *testing.T) {
	src := `type Grid = int[][];

class Box<T> {
    ?Part[][] cells = null;
    int[][][] cube = [];
}

func f(int[][] g, Box<string[][]> b): int[][] | string {
    any x = [[1]] as int[][];
    return x;
}

any y = f<int[][]>([[1]], Box<string[][]>());
`
	got := roundtrip(t, src)
	parseOK(t, got)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}
