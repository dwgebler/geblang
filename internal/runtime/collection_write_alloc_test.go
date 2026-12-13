package runtime_test

import (
	"testing"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

func noSignatures(runtime.Value, *ast.TypeRef) bool { return true }

func TestCollectionWrite_PrimitiveElementsDoNotAllocate(t *testing.T) {
	// Arrange
	list := &runtime.List{}
	if matched, _ := runtime.CheckCollectionType(list, collectionType(t, "list<int>"), matchesLeaf); !matched {
		t.Fatal("empty list rejected list<int>")
	}
	dict := runtime.NewDict()
	if matched, _ := runtime.CheckCollectionType(dict, collectionType(t, "dict<string,int>"), matchesLeaf); !matched {
		t.Fatal("empty dict rejected dict<string,int>")
	}
	var key, value runtime.Value = runtime.String{Value: "k"}, runtime.SmallInt{Value: 1}
	values := []runtime.Value{value}

	// Act
	listAllocs := testing.AllocsPerRun(100, func() {
		runtime.CollectionWriteMatches(list, 0, value, noSignatures)
		runtime.CollectionExtendMatches(list, values, noSignatures)
	})
	dictAllocs := testing.AllocsPerRun(100, func() {
		runtime.CollectionDictWriteMatches(dict, key, value, noSignatures)
	})

	// Assert
	if listAllocs != 0 || dictAllocs != 0 {
		t.Fatalf("typed writes allocate: list %.0f, dict %.0f per run", listAllocs, dictAllocs)
	}
}

func TestCollectionWrite_SignatureElementsStillUseTheCheck(t *testing.T) {
	// Arrange
	list := &runtime.List{}
	if matched, _ := runtime.CheckCollectionType(list, collectionType(t, "list<func(int): int>"), matchesLeaf); !matched {
		t.Fatal("empty list rejected list<func(int): int>")
	}
	reject := func(runtime.Value, *ast.TypeRef) bool { return false }
	fn := runtime.Function{Name: "f"}

	// Act
	accepted := runtime.CollectionWriteMatches(list, 0, fn, reject)

	// Assert
	if accepted {
		t.Fatal("a signature element bypassed the backend check")
	}
}
