package native

import (
	"errors"
	"strings"
	"testing"

	"geblang/internal/runtime"
)

func lowerDepthLimit(t *testing.T, limit int) {
	saved := runtime.MaxValueDepth
	runtime.MaxValueDepth = limit
	t.Cleanup(func() { runtime.MaxValueDepth = saved })
}

func listDeep(depth int) *runtime.List {
	l := &runtime.List{}
	for i := 0; i < depth; i++ {
		l = &runtime.List{Elements: []runtime.Value{l}}
	}
	return l
}

func TestNativeWalkers_PastTheDepthLimit_Refuse(t *testing.T) {
	// Arrange
	lowerDepthLimit(t, 20)
	registry := NewBuiltinRegistry()
	handle, err := registry.Call("store", "new", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	_, keyErr := DictKeyChecked(listDeep(30))
	_, storeErr := registry.Call("store", "set", []runtime.Value{handle, runtime.String{Value: "k"}, listDeep(30)})
	_, cloneErr := registry.Call("clone", "deep", []runtime.Value{listDeep(30)})
	_, freezeErr := registry.Call("freeze", "deep", []runtime.Value{listDeep(30)})

	// Assert
	for name, err := range map[string]error{"key": keyErr, "store": storeErr, "clone": cloneErr, "freeze": freezeErr} {
		if !errors.Is(err, runtime.ErrValueTooDeep) {
			t.Errorf("%s: err = %v, want ErrValueTooDeep", name, err)
		}
	}
}

func TestNativeWalkers_WithinTheDepthLimit_Work(t *testing.T) {
	// Arrange
	lowerDepthLimit(t, 20)

	// Act
	_, err := DictKeyChecked(listDeep(15))

	// Assert
	if err != nil {
		t.Fatalf("key err = %v", err)
	}
}

func TestDumpValue_PastTheDepthLimit_MarksTheCut(t *testing.T) {
	// Arrange
	lowerDepthLimit(t, 3)

	// Act
	text := DumpValue(listDeep(6))

	// Assert
	if !strings.Contains(text, "list[...]") || strings.Count(text, "list[") != 4 {
		t.Fatalf("dump = %s", text)
	}
}
