package transpilert

import "testing"

func TestOrderedDictMissingKeyReads(t *testing.T) {
	d := NewOrderedDict[string, int64]()
	d.Set("a", 1)
	if d.GetAny("x") != nil || d.GetAny("a") != int64(1) {
		t.Fatalf("GetAny: got %v / %v", d.GetAny("x"), d.GetAny("a"))
	}
	if d.GetPtr("x") != nil || *d.GetPtr("a") != 1 {
		t.Fatal("GetPtr: wrong result")
	}
	func() {
		defer func() {
			e, ok := recover().(*Error)
			if !ok || e.Class != "TypeError" || e.Message != "boom" {
				t.Fatalf("MustGet: got %v", e)
			}
		}()
		d.MustGet("x", "TypeError", "boom")
	}()
	func() {
		defer func() {
			r := recover()
			if _, isErr := r.(*Error); isErr {
				t.Fatal("GetPresent must not raise a catchable Geblang error")
			}
			if _, ok := r.(MissingKeyUnsupported); !ok {
				t.Fatalf("GetPresent: got %v", r)
			}
		}()
		d.GetPresent("x")
	}()
}
