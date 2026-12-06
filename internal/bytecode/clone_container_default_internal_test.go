package bytecode

import (
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestCloneContainerDefaultKeepsDictInsertionOrder(t *testing.T) {
	for _, size := range []int{3, 40} {
		source := runtime.NewDict()
		var want []string
		for i := size; i > 0; i-- {
			key := runtime.NewInt64(int64(i * 7 % 101))
			dk := native.DictKey(key)
			source.PutEntry(dk, runtime.DictEntry{Key: key, Value: runtime.NewInt64(int64(i))})
			want = append(want, dk)
		}
		clone, ok := cloneContainerDefault(source).(runtime.Dict)
		if !ok {
			t.Fatalf("clone of a dict is %T", cloneContainerDefault(source))
		}
		got := clone.OrderedKeys()
		if len(got) != len(want) {
			t.Fatalf("size %d: clone has %d keys, want %d", size, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("size %d: clone key order %v, want %v", size, got, want)
			}
		}
		clone.PutEntry("extra", runtime.DictEntry{Key: runtime.String{Value: "extra"}, Value: runtime.Null{}})
		if source.Len() != size {
			t.Fatalf("size %d: writing the clone changed the source", size)
		}
	}
}
