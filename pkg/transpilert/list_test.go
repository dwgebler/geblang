package transpilert

import (
	"reflect"
	"testing"
)

func TestListAliasesShareStorage(t *testing.T) {
	a := NewList([]int64{1})
	b := a
	b.Push(2)
	a.Insert(0, 0)
	if !reflect.DeepEqual(b.Items(), []int64{0, 1, 2}) {
		t.Fatalf("alias = %v", b.Items())
	}
	if got := a.At(-1); got != 2 {
		t.Fatalf("At(-1) = %d", got)
	}
}

func TestListViewSharesAndEnforcesElementType(t *testing.T) {
	ints := NewList([]int64{1, 2})
	view := ViewList(ints, "list<int>", false)
	view.Push(int64(3))
	view.SetAt(0, 10)
	ints.Push(4)
	if !reflect.DeepEqual(ints.Items(), []int64{10, 2, 3, 4}) {
		t.Fatalf("typed = %v", ints.Items())
	}
	if view.Len() != 4 || view.At(3) != int64(4) {
		t.Fatalf("view = %v", view.Items())
	}
	view.Reverse()
	view.RemoveAt(0)
	if !reflect.DeepEqual(ints.Items(), []int64{3, 2, 10}) {
		t.Fatalf("after reverse/removeAt = %v", ints.Items())
	}
	for verb, write := range map[string]func(){
		"push":      func() { view.Push("x") },
		"assign":    func() { view.SetAt(0, "x") },
		"insert":    func() { view.Insert(0, 1.5) },
		"push null": func() { view.Push(nil) },
	} {
		func() {
			defer func() {
				e, ok := recover().(*Error)
				if !ok || e.Class != "TypeError" {
					t.Fatalf("%s: panic = %v", verb, e)
				}
			}()
			write()
		}()
	}
	if ints.Len() != 3 {
		t.Fatalf("rejected writes changed the list: %v", ints.Items())
	}
}

func TestListViewOfNullableElements(t *testing.T) {
	one := int64(1)
	maybe := NewList([]*int64{&one})
	view := ViewList(maybe, "list<?int>", true)
	view.Push(nil)
	view.Push(int64(5))
	if got := Show(view); got != "[1, null, 5]" {
		t.Fatalf("Show = %s", got)
	}
}

func TestDictViewSharesAndEnforcesValueType(t *testing.T) {
	d := NewOrderedDict[string, int64]()
	d.Set("a", 1)
	view := ViewDict[string, any](d, "dict<string, int>")
	view.Set("b", int64(2))
	if v, ok := d.Get("b"); !ok || v != 2 {
		t.Fatalf("typed Get(b) = %v, %v", v, ok)
	}
	if v, ok := view.Get("missing"); ok || v != nil {
		t.Fatalf("view miss = %v, %v", v, ok)
	}
	view.Delete("a")
	if d.Len() != 1 {
		t.Fatalf("Len = %d", d.Len())
	}
	defer func() {
		e, ok := recover().(*Error)
		if !ok || e.Message != "cannot assign string to dict<string, int>" {
			t.Fatalf("panic = %v", e)
		}
	}()
	view.Set("c", "x")
}

func TestAsListViewsTypedList(t *testing.T) {
	names := NewList([]string{"a"})
	view := AsList(any(names))
	view.Push("b")
	if names.Len() != 2 {
		t.Fatalf("names = %v", names.Items())
	}
	defer func() {
		e, ok := recover().(*Error)
		if !ok || e.Message != "cannot push int to list<string>" {
			t.Fatalf("panic = %v", e)
		}
	}()
	view.Push(int64(1))
}

func BenchmarkSlicePushIndexBaseline(b *testing.B) {
	for b.Loop() {
		xs := []int64{}
		for i := int64(0); i < 1000; i++ {
			xs = append(xs, i)
		}
		var sum int64
		for i := 0; i < len(xs); i++ {
			sum += xs[i]
		}
		_ = sum
	}
}

func BenchmarkListPushIndex(b *testing.B) {
	for b.Loop() {
		xs := NewList([]int64{})
		for i := int64(0); i < 1000; i++ {
			xs.Push(i)
		}
		var sum int64
		for i := 0; i < xs.Len(); i++ {
			sum += xs.At(i)
		}
		_ = sum
	}
}

func BenchmarkListRange(b *testing.B) {
	xs := NewList(make([]int64, 1000))
	for b.Loop() {
		var sum int64
		for _, x := range xs.Items() {
			sum += x
		}
		_ = sum
	}
}
