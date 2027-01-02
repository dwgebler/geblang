package runtime

import (
	"testing"

	"geblang/internal/parser"
)

func selectTestDict() Dict {
	d := NewDict()
	for _, key := range []string{"b", "a", "c"} {
		name := String{Value: key}
		d.PutEntry("s:"+key, DictEntry{Key: name, Value: name})
	}
	return d
}

func TestEntriesCopy_ChangedCopy_LeavesTheDict(t *testing.T) {
	d := selectTestDict()

	entries := d.EntriesCopy(1)
	delete(entries, "s:a")

	if d.Len() != 3 || len(entries) != 2 {
		t.Fatalf("dict has %d entries and the copy %d, want 3 and 2", d.Len(), len(entries))
	}
}

func TestFindEntry_SeveralMatches_ReturnsTheFirstInOrder(t *testing.T) {
	d := selectTestDict()

	entry, ok := d.FindEntry(func(e DictEntry) bool { return e.Key.(String).Value < "c" })
	_, missing := d.FindEntry(func(DictEntry) bool { return false })

	if !ok || entry.Key.(String).Value != "b" || missing {
		t.Fatalf("got %v %v, missing %v", entry.Key, ok, missing)
	}
}

func TestSharedCollectionType_SameTypeAndForm_IsOneRecord(t *testing.T) {
	ref, err := parser.ParseTypeRef("list<int>")
	if err != nil {
		t.Fatal(err)
	}

	first, again, fallback := sharedCollectionType(ref, false), sharedCollectionType(ref, false), sharedCollectionType(ref, true)

	if first != again || first == fallback || fallback.ref != ref || !fallback.fallback {
		t.Fatalf("records: %p %p %p", first, again, fallback)
	}
}
