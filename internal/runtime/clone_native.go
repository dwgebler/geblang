package runtime

import "unsafe"

// cloneNDArray copies an array's buffer once per walk, so views of one array stay views of one copied buffer.
func (s *cloneState) cloneNDArray(array *NDArray) *NDArray {
	if array == nil {
		return nil
	}
	if cloned, ok := s.arrays[array]; ok {
		return cloned
	}
	if s.arrays == nil {
		s.arrays = map[*NDArray]*NDArray{}
	}
	if array.Cow != nil {
		array.Cow.mu.Lock()
		defer array.Cow.mu.Unlock()
	}
	cloned := &NDArray{
		F64:     cloneBuffer(s, array.F64),
		I64:     cloneBuffer(s, array.I64),
		Dtype:   array.Dtype,
		Shape:   append([]int(nil), array.Shape...),
		Strides: append([]int(nil), array.Strides...),
		Offset:  array.Offset,
	}
	s.arrays[array] = cloned
	return cloned
}

func cloneBuffer[T float64 | int64](s *cloneState, buffer []T) []T {
	if buffer == nil {
		return nil
	}
	if cap(buffer) == 0 {
		return []T{}
	}
	key := uintptr(unsafe.Pointer(unsafe.SliceData(buffer)))
	if cloned, ok := s.buffers[key].([]T); ok && len(cloned) == len(buffer) {
		return cloned
	}
	if s.buffers == nil {
		s.buffers = map[uintptr]any{}
	}
	cloned := append([]T(nil), buffer...)
	s.buffers[key] = cloned
	return cloned
}

func (s *cloneState) cloneDFExpr(expr *DFExpr) *DFExpr {
	if expr == nil {
		return nil
	}
	if cloned, ok := s.exprs[expr]; ok {
		return cloned
	}
	if s.exprs == nil {
		s.exprs = map[*DFExpr]*DFExpr{}
	}
	cloned := &DFExpr{Kind: expr.Kind, Col: expr.Col, Op: expr.Op}
	s.exprs[expr] = cloned
	cloned.Lit = s.cloneValue(expr.Lit)
	cloned.Left = s.cloneDFExpr(expr.Left)
	cloned.Right = s.cloneDFExpr(expr.Right)
	return cloned
}

// isolateNDArray gives an isolated copy a copy-on-write share of the source buffer, one handle per buffer per walk so its views stay consistent.
func (s *cloneState) isolateNDArray(array *NDArray) *NDArray {
	if array == nil {
		return nil
	}
	if cloned, ok := s.arrays[array]; ok {
		return cloned
	}
	if s.arrays == nil {
		s.arrays = map[*NDArray]*NDArray{}
	}
	if array.Cow != nil {
		array.Cow.mu.Lock()
		defer array.Cow.mu.Unlock()
	}
	if !array.sharedSource() {
		cloned := &NDArray{F64: cloneBuffer(s, array.F64), I64: cloneBuffer(s, array.I64), Dtype: array.Dtype, Shape: append([]int(nil), array.Shape...), Strides: append([]int(nil), array.Strides...), Offset: array.Offset}
		s.arrays[array] = cloned
		return cloned
	}
	key := ndBufferKey(array)
	cow := s.cows[key]
	if cow == nil {
		cow = &NDCow{}
		if s.cows == nil {
			s.cows = map[uintptr]*NDCow{}
		}
		s.cows[key] = cow
	}
	cloned := &NDArray{F64: array.F64, I64: array.I64, Dtype: array.Dtype, Shape: array.Shape, Strides: array.Strides, Offset: array.Offset, Cow: cow}
	cow.mu.Lock()
	if cow.private.Load() {
		cloned.F64, cloned.I64 = cow.f64, cow.i64
	} else {
		cow.arrays = append(cow.arrays, cloned)
	}
	cow.mu.Unlock()
	s.arrays[array] = cloned
	return cloned
}

func ndBufferKey(array *NDArray) uintptr {
	if cap(array.F64) > 0 {
		return uintptr(unsafe.Pointer(unsafe.SliceData(array.F64)))
	}
	if cap(array.I64) > 0 {
		return uintptr(unsafe.Pointer(unsafe.SliceData(array.I64)))
	}
	return uintptr(unsafe.Pointer(array))
}
