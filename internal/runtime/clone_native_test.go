package runtime

import (
	"sync"
	"testing"
)

func TestCloneValueCopiesNDArrayBufferOncePerWalk(t *testing.T) {
	base := &NDArray{F64: []float64{1, 2, 3, 4}, Dtype: NDFloat64, Shape: []int{2, 2}, Strides: []int{2, 1}}
	view := &NDArray{F64: base.F64, Dtype: NDFloat64, Shape: []int{1, 2}, Strides: []int{2, 1}, Offset: 2}
	copied := CloneValue(&List{Elements: []Value{base, view, base}}).(*List)
	cb, cv := copied.Elements[0].(*NDArray), copied.Elements[1].(*NDArray)
	if cb == base || &cb.F64[0] == &base.F64[0] {
		t.Fatalf("copy shares the original buffer")
	}
	if &cv.F64[0] != &cb.F64[0] || cv.Offset != 2 {
		t.Fatalf("copied view does not share the copied buffer")
	}
	if copied.Elements[2] != cb {
		t.Fatalf("one array referenced twice was copied twice")
	}
}

func TestCloneValueCopiesDFExprLiterals(t *testing.T) {
	lit := &List{Elements: []Value{SmallInt{Value: 1}}}
	leaf := &DFExpr{Kind: "lit", Lit: lit}
	expr := &DFExpr{Kind: "bin", Op: "eq", Left: &DFExpr{Kind: "col", Col: "x"}, Right: leaf}
	copied := CloneValue(expr).(*DFExpr)
	if copied == expr || copied.Right == leaf || copied.Left == expr.Left {
		t.Fatalf("expression tree was not copied")
	}
	if copied.Right.Lit == Value(lit) || copied.Op != "eq" || copied.Left.Col != "x" {
		t.Fatalf("copied expression %+v shares its literal or lost fields", copied)
	}
}

func isolateArrays(values ...*NDArray) []*NDArray {
	in := make([]VMValue, len(values))
	for i, value := range values {
		in[i] = VMValue{Kind: VMKindBoxed, Boxed: value}
	}
	out := CloneVMValues(in)
	arrays := make([]*NDArray, len(out))
	for i, value := range out {
		arrays[i] = value.Boxed.(*NDArray)
	}
	return arrays
}

func TestIsolatedNDArraySharesBufferUntilWritten(t *testing.T) {
	host := &NDArray{F64: []float64{1, 2, 3, 4}, Dtype: NDFloat64, Shape: []int{2, 2}, Strides: []int{2, 1}}
	row := host.View([]int{1, 2}, []int{2, 1}, 2)
	copies := isolateArrays(host, row)
	grid, lower := copies[0], copies[1]
	if &grid.F64[0] != &host.F64[0] || &lower.F64[0] != &host.F64[0] {
		t.Fatalf("a read-only isolated copy should share the host buffer")
	}
	late := grid.View([]int{2, 2}, []int{1, 2}, 0)
	lower.PrepareWrite()
	lower.F64[lower.Offset] = 30
	if host.F64[2] != 3 {
		t.Fatalf("write through an isolated view reached the host: %v", host.F64)
	}
	if grid.F64[2] != 30 || late.F64[2] != 30 || &grid.F64[0] != &late.F64[0] {
		t.Fatalf("views made before and after the copy disagree: %v %v %v", grid.F64, lower.F64, late.F64)
	}
	again := isolateArrays(host)[0]
	if again.F64[2] != 3 {
		t.Fatalf("a later isolated copy saw an earlier request's write")
	}
}

func TestIsolatingAPrivateBufferCopiesIt(t *testing.T) {
	host := &NDArray{I64: []int64{1, 2}, Dtype: NDInt64, Shape: []int{2}, Strides: []int{1}}
	owned := isolateArrays(host)[0]
	owned.PrepareWrite()
	owned.I64[0] = 5
	nested := isolateArrays(owned)[0]
	if &nested.I64[0] == &owned.I64[0] || nested.I64[0] != 5 {
		t.Fatalf("a copy of a request-owned buffer must be independent and current")
	}
}

func TestConcurrentIsolatedNDArrayWritesStayPrivate(t *testing.T) {
	host := &NDArray{F64: make([]float64, 64), Dtype: NDFloat64, Shape: []int{64}, Strides: []int{1}}
	view := host.View([]int{32}, []int{1}, 32)
	var wg sync.WaitGroup
	results := make([][]float64, 8)
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func(r int) {
			defer wg.Done()
			copies := isolateArrays(host, view)
			for i := 0; i < 32; i++ {
				copies[1].PrepareWrite()
				copies[1].F64[copies[1].Offset+i] = float64(r)
			}
			results[r] = copies[0].F64
		}(r)
	}
	wg.Wait()
	for r, got := range results {
		if got[0] != 0 || got[63] != float64(r) {
			t.Fatalf("request %d saw %v", r, got)
		}
	}
	if host.F64[63] != 0 {
		t.Fatalf("host buffer was written")
	}
}

func BenchmarkIsolateReadOnlyNDArray(b *testing.B) {
	host := &NDArray{F64: make([]float64, 1<<20), Dtype: NDFloat64, Shape: []int{1 << 20}, Strides: []int{1}}
	globals := []VMValue{{Kind: VMKindBoxed, Boxed: host}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		out := CloneVMValues(globals)
		_ = out[0].Boxed.(*NDArray).F64[0]
	}
}
