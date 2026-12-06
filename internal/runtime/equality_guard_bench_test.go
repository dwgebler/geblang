package runtime

import "testing"

func nestedList(depth, width int) *List {
	if depth == 0 {
		elements := make([]Value, width)
		for i := range elements {
			elements[i] = SmallInt{Value: int64(i)}
		}
		return &List{Elements: elements}
	}
	return &List{Elements: []Value{SmallInt{Value: int64(depth)}, nestedList(depth-1, width), String{Value: "x"}}}
}

func wideList(n int) *List {
	elements := make([]Value, n)
	for i := range elements {
		elements[i] = &List{Elements: []Value{SmallInt{Value: int64(i)}, String{Value: "v"}}}
	}
	return &List{Elements: elements}
}

func BenchmarkValuesEqualDeepAcyclic(b *testing.B) {
	left, right := nestedList(200, 8), nestedList(200, 8)
	for b.Loop() {
		if !ValuesEqual(left, right) {
			b.Fatal("unequal")
		}
	}
}

func BenchmarkValuesEqualWideAcyclic(b *testing.B) {
	left, right := wideList(1000), wideList(1000)
	for b.Loop() {
		if !ValuesEqual(left, right) {
			b.Fatal("unequal")
		}
	}
}

func BenchmarkValuesEqualShallow(b *testing.B) {
	left, right := wideList(4), wideList(4)
	for b.Loop() {
		if !ValuesEqual(left, right) {
			b.Fatal("unequal")
		}
	}
}

func TestValuesEqualSelfContainingWide(t *testing.T) {
	left, right := &List{}, &List{}
	for range 3 {
		left.Elements = append(left.Elements, left)
		right.Elements = append(right.Elements, right)
	}
	if !ValuesEqual(left, right) {
		t.Fatal("self-containing lists of the same shape compare unequal")
	}
	right.Elements = append(right.Elements, SmallInt{Value: 1})
	if ValuesEqual(left, right) {
		t.Fatal("self-containing lists of different lengths compare equal")
	}
}
