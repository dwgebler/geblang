package main

import "testing"

func TestCloneDeepCopiesNDArrayStorage_AcrossCachedAndBuiltPaths(t *testing.T) {
	donor := `module donor;
import ndarray as nd;
export class Model {
    any weights;
    any row;
    func Model() {
        this.weights = nd.array([[1.0, 2.0], [3.0, 4.0]]);
        this.row = this.weights.slice([[0, 1]]);
    }
}
`
	app := `module app;
import io;
import clone;
import donor;
export func main(list<string> args): int {
    let m = donor.Model();
    let copy = clone.deep(m);
    let row = copy.row;
    row.set([0, 1], 50.0);
    let weights = copy.weights;
    let original = m.weights;
    io.println("${weights.get([0, 1])} ${original.get([0, 1])}");
    return 0;
}
`
	want := "50 2\n"
	for _, lane := range projectLanes(t, map[string]string{"donor.gb": donor, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
