package runtime

import (
	"slices"
	"testing"
)

func numberedDict(n int) Dict {
	d := NewDict()
	for i := range n {
		key := SmallInt{Value: int64(i)}
		d.PutEntry(string(rune('a'+i)), DictEntry{Key: key, Value: key})
	}
	return d
}

func TestForEachEntry_TaskStartsDuringTheWalk_VisitsTheEntriesLeft(t *testing.T) {
	legacy := DictFromEntries(map[string]DictEntry{"a": {Key: SmallInt{Value: 0}}, "b": {Key: SmallInt{Value: 1}}, "c": {Key: SmallInt{Value: 2}}}, &[]string{"a", "b", "c"})
	for name, d := range map[string]Dict{"small": numberedDict(3), "large": numberedDict(20), "from entries": legacy} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			want := d.OrderedKeys()
			var visited []string

			// Act
			d.ForEachEntry(func(key string, _ DictEntry) bool {
				if len(visited) == 0 {
					AsyncEnter()
				}
				visited = append(visited, key)
				done := make(chan struct{})
				go func() {
					d.PutEntry("z"+key, DictEntry{Key: Null{}, Value: Null{}})
					close(done)
				}()
				<-done
				return true
			})
			AsyncLeave()

			// Assert
			if got := visited[:len(want)]; !slices.Equal(got, want) {
				t.Fatalf("visited %v, want %v", visited, want)
			}
		})
	}
}

func TestListWalk_TaskStartsDuringTheWalk_ReadsAPrivateCopy(t *testing.T) {
	// Arrange
	list := &List{Elements: []Value{SmallInt{Value: 1}, SmallInt{Value: 2}, SmallInt{Value: 3}}}
	walk := list.Walk()
	first := walk.At(0)

	// Act
	AsyncEnter()
	second := walk.At(1)
	list.SetAt(2, String{Value: "changed"})
	third := walk.At(2)
	AsyncLeave()

	// Assert
	if first != (SmallInt{Value: 1}) || second != (SmallInt{Value: 2}) || third != (SmallInt{Value: 3}) {
		t.Fatalf("got %v %v %v", first, second, third)
	}
}

func TestSetValues_LockingOn_OrdersElementsByKey(t *testing.T) {
	// Arrange
	s := NewSet(map[string]SetEntry{"b": {Value: SmallInt{Value: 2}}, "a": {Value: SmallInt{Value: 1}}})
	AsyncEnter()
	defer AsyncLeave()

	// Act
	values := SetValues(s)

	// Assert
	if !slices.Equal(values, []Value{SmallInt{Value: 1}, SmallInt{Value: 2}}) {
		t.Fatalf("got %v", values)
	}
}
