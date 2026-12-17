package native

import (
	"fmt"

	"geblang/internal/runtime"
)

func errFrozenList() error {
	return runtime.ClassifiedError{Class: "ImmutableError", Message: "cannot modify frozen list"}
}

// ListShift removes the first element in place; a no-op on an empty list.
func ListShift(list *runtime.List, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("list.shift expects no arguments")
	}
	if list.Frozen {
		return nil, errFrozenList()
	}
	list.RemoveAt(0)
	return list, nil
}

// ListTake implements takeFirst, takeLast and takeAt: remove one element and return it.
func ListTake(list *runtime.List, method string, args []runtime.Value) (runtime.Value, error) {
	var i int
	switch method {
	case "takeFirst", "takeLast":
		if len(args) != 0 {
			return nil, fmt.Errorf("list.%s expects no arguments", method)
		}
		if list.Frozen {
			return nil, errFrozenList()
		}
		take := list.RemoveLast
		if method == "takeFirst" {
			take = func() (runtime.Value, bool) { return list.RemoveAt(0) }
		}
		taken, ok := take()
		if !ok {
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: "list." + method + " on empty list"}
		}
		return taken, nil
	case "takeAt":
		if len(args) != 1 {
			return nil, fmt.Errorf("list.takeAt expects one argument")
		}
		n, ok := IntValueToBigInt(args[0])
		if !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("list.takeAt: index must be int, got %s", args[0].TypeName())}
		}
		if !n.IsInt64() {
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: "list.takeAt: index out of range"}
		}
		idx := n.Int64()
		size := int64(list.Len())
		if idx < 0 {
			idx += size
		}
		if idx < 0 || idx >= size {
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: "list.takeAt: index out of range"}
		}
		i = int(idx)
	default:
		return nil, fmt.Errorf("unknown method list.%s", method)
	}
	if list.Frozen {
		return nil, errFrozenList()
	}
	taken, ok := list.RemoveAt(i)
	if !ok {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "list.takeAt: index out of range"}
	}
	return taken, nil
}

// SharedListReceiver returns the list a method reads: the receiver, or a private copy for a read-only method while tasks or shared servers run.
func SharedListReceiver(list *runtime.List, method string) *runtime.List {
	if !runtime.AsyncActive() {
		return list
	}
	switch method {
	case "toList", "length", "isEmpty", "get":
		return list
	}
	if IsInPlaceMethod(method) {
		return list
	}
	return list.Snapshot()
}
