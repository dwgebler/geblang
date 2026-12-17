package runtime

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

// NDArray dtype names.
const (
	NDFloat64 = "float64"
	NDInt64   = "int64"
)

// NDArray is an N-dimensional array over one contiguous typed buffer;
// slices/transposes are views sharing the buffer via shape/strides/offset.
type NDArray struct {
	F64     []float64
	I64     []int64
	Dtype   string
	Shape   []int
	Strides []int
	Offset  int
	// Cow, when set, marks an isolated copy that shares its buffer until written.
	Cow *NDCow
}

func (v *NDArray) TypeName() string { return "ndarray.NDArray" }

func (v *NDArray) Inspect() string {
	dims := make([]string, len(v.Shape))
	for i, d := range v.Shape {
		dims[i] = fmt.Sprintf("%d", d)
	}
	return "<ndarray " + v.Dtype + " [" + strings.Join(dims, "x") + "]>"
}

// Size returns the element count described by the shape.
func (v *NDArray) Size() int {
	n := 1
	for _, d := range v.Shape {
		n *= d
	}
	return n
}

// ElemOffset converts a multi-index to the buffer offset.
func (v *NDArray) ElemOffset(index []int) int {
	off := v.Offset
	for i, ix := range index {
		off += ix * v.Strides[i]
	}
	return off
}

// IsContiguous reports row-major contiguity (reshape can be a view).
func (v *NDArray) IsContiguous() bool {
	stride := 1
	for i := len(v.Shape) - 1; i >= 0; i-- {
		if v.Shape[i] != 1 && v.Strides[i] != stride {
			return false
		}
		stride *= v.Shape[i]
	}
	return true
}

// RowMajorStrides builds contiguous strides for a shape.
func RowMajorStrides(shape []int) []int {
	strides := make([]int, len(shape))
	stride := 1
	for i := len(shape) - 1; i >= 0; i-- {
		strides[i] = stride
		stride *= shape[i]
	}
	return strides
}

// NDCow is the buffer an isolated copy and its views share with the source until one of them writes.
type NDCow struct {
	mu      sync.Mutex
	arrays  []*NDArray
	private atomic.Bool
	// f64 and i64 are the private buffer, kept for copies that join after the first write.
	f64 []float64
	i64 []int64
}

// PrepareWrite gives the array and every view sharing its copy-on-write buffer a private buffer before the first write.
func (v *NDArray) PrepareWrite() {
	cow := v.Cow
	if cow == nil || cow.private.Load() {
		return
	}
	cow.mu.Lock()
	defer cow.mu.Unlock()
	if cow.private.Load() {
		return
	}
	var f64 []float64
	var i64 []int64
	if v.F64 != nil {
		f64 = append([]float64(nil), v.F64...)
	}
	if v.I64 != nil {
		i64 = append([]int64(nil), v.I64...)
	}
	v.F64, v.I64 = f64, i64
	for _, array := range cow.arrays {
		array.F64, array.I64 = f64, i64
	}
	cow.arrays = nil
	cow.f64, cow.i64 = f64, i64
	cow.private.Store(true)
}

// View returns an array over v's buffer with its own layout, sharing v's copy-on-write state.
func (v *NDArray) View(shape, strides []int, offset int) *NDArray {
	view := &NDArray{Dtype: v.Dtype, Shape: shape, Strides: strides, Offset: offset, Cow: v.Cow}
	if v.Cow == nil {
		view.F64, view.I64 = v.F64, v.I64
		return view
	}
	v.Cow.mu.Lock()
	view.F64, view.I64 = v.F64, v.I64
	if !v.Cow.private.Load() {
		v.Cow.arrays = append(v.Cow.arrays, view)
	}
	v.Cow.mu.Unlock()
	return view
}

// sharedSource reports whether v's buffer may be shared by a new isolated copy: a request-owned private buffer may still be written by its owner.
func (v *NDArray) sharedSource() bool {
	return v.Cow == nil || !v.Cow.private.Load()
}
