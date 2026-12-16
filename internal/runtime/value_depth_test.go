package runtime

import (
	"errors"
	"strings"
	"testing"
)

func withDepthLimit(t *testing.T, limit int) {
	saved := MaxValueDepth
	MaxValueDepth = limit
	t.Cleanup(func() { MaxValueDepth = saved })
}

func listNestedTo(depth int) *List {
	l := &List{}
	for i := 0; i < depth; i++ {
		l = &List{Elements: []Value{l}}
	}
	return l
}

func TestValueWalkers_PastTheDepthLimit_Refuse(t *testing.T) {
	// Arrange
	withDepthLimit(t, 20)
	deep := listNestedTo(30)

	// Act
	_, cloneErr := CloneValueChecked(deep)
	_, snapshotErr := CloneSnapshotChecked(deep)
	_, freezeErr := DeepFreezeChecked(listNestedTo(30))
	_, copyErr := DeepCopy(deep, nil)

	// Assert
	for name, err := range map[string]error{"clone": cloneErr, "snapshot": snapshotErr, "freeze": freezeErr, "deepCopy": copyErr} {
		if !errors.Is(err, ErrValueTooDeep) {
			t.Errorf("%s: err = %v, want ErrValueTooDeep", name, err)
		}
	}
	if IsDeepFrozen(DeepFreeze(listNestedTo(30))) {
		t.Error("a value deeper than the limit was reported deep-frozen")
	}
	if ValuesEqual(listNestedTo(30), listNestedTo(30)) {
		t.Error("values deeper than the limit compared equal")
	}
}

func TestValueWalkers_WithinTheDepthLimit_Work(t *testing.T) {
	// Arrange
	withDepthLimit(t, 20)

	// Act
	copied, err := CloneValueChecked(listNestedTo(15))
	frozen, freezeErr := DeepFreezeChecked(listNestedTo(15))

	// Assert
	if err != nil || freezeErr != nil {
		t.Fatalf("clone err = %v, freeze err = %v", err, freezeErr)
	}
	if !ValuesEqual(copied, listNestedTo(15)) || !IsDeepFrozen(frozen) {
		t.Fatal("a value within the limit did not copy and freeze intact")
	}
}

func TestInspect_PastTheDepthLimit_MarksTheCut(t *testing.T) {
	// Arrange
	withDepthLimit(t, 5)

	// Act
	text := listNestedTo(8).Inspect()

	// Assert
	if text != strings.Repeat("[", 5)+"[...]"+strings.Repeat("]", 5) {
		t.Fatalf("inspect = %s", text)
	}
}

func TestValuePath_DeepPath_StillFindsCycles(t *testing.T) {
	// Arrange
	root := listNestedTo(200)
	inner := root
	for i := 0; i < 199; i++ {
		inner = inner.Elements[0].(*List)
	}
	inner.Elements = append(inner.Elements, root)

	// Act
	text := root.Inspect()

	// Assert
	if !strings.Contains(text, "[...]") {
		t.Fatal("a cycle 200 levels down was not marked")
	}
}
