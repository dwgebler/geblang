package runtime

import (
	"fmt"
	"sync"
	"testing"
)

func TestResolveInheritedTypeBindings_ObjectsOfOneClassKeepTheirOwnTypes(t *testing.T) {
	box := &Class{Name: "Box", TypeParameters: []string{"T"}}
	listBox := &Class{Name: "ListBox", TypeParameters: []string{"T"}, Parent: box, ParentArguments: []string{"list<T>"}}
	type seen struct{ own, parent string }
	const count = 64
	got := make([]seen, count)

	var group sync.WaitGroup
	for i := range count {
		group.Go(func() {
			instance := NewInstance(listBox, nil)
			instance.TypeBindings = map[string]string{"T": "string"}
			ResolveInheritedTypeBindings(instance)
			instance.BindTypeParameter("T", fmt.Sprintf("Item%d", i%3))
			ResolveInheritedTypeBindings(instance)
			got[i] = seen{own: instance.BindingsIn(listBox)["T"], parent: instance.BindingsIn(box)["T"]}
		})
	}
	group.Wait()

	for i, types := range got {
		own := fmt.Sprintf("Item%d", i%3)
		if want := (seen{own: own, parent: "list<" + own + ">"}); types != want {
			t.Fatalf("object %d sees %+v, want %+v", i, types, want)
		}
	}
}
