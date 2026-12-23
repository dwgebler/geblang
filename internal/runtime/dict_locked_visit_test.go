package runtime

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

func legacyDict(n int) Dict {
	entries := map[string]DictEntry{}
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("k%02d", i)
		entries[DictStringKeyPrefix+key] = DictEntry{Key: String{Value: key}, Value: SmallInt{Value: int64(i)}}
	}
	return DictFromEntries(entries, nil)
}

func orderedDict(n int) Dict {
	d := NewDictHint(n)
	for i := n - 1; i >= 0; i-- {
		putString(d, fmt.Sprintf("k%02d", i), int64(i))
	}
	return d
}

func visitKeys(visit func(func(string, DictEntry) bool), stopAfter int) string {
	var parts []string
	visit(func(_ string, entry DictEntry) bool {
		parts = append(parts, fmt.Sprintf("%s=%d", entry.Key.(String).Value, entry.Value.(SmallInt).Value))
		return stopAfter <= 0 || len(parts) < stopAfter
	})
	return strings.Join(parts, ",")
}

func sortedParts(text string) string {
	parts := strings.Split(text, ",")
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func TestDictLockedVisit_MatchesUnlockedAcrossSizes(t *testing.T) {
	for _, build := range []func(int) Dict{legacyDict, orderedDict} {
		for _, n := range []int{0, 1, 15, 16, 17, 40} {
			d := build(n)
			wantOrdered := visitKeys(d.ForEachEntry, 0)
			wantRange := sortedParts(visitKeys(d.RangeEntries, 0))
			wantStopped := visitKeys(d.ForEachEntry, 3)

			AsyncEnter()
			gotOrdered := visitKeys(d.ForEachEntry, 0)
			gotRange := sortedParts(visitKeys(d.RangeEntries, 0))
			gotStopped := visitKeys(d.ForEachEntry, 3)
			AsyncLeave()

			if gotOrdered != wantOrdered || gotRange != wantRange || gotStopped != wantStopped {
				t.Fatalf("n=%d locked visit = %q / %q / %q, want %q / %q / %q", n, gotOrdered, gotRange, gotStopped, wantOrdered, wantRange, wantStopped)
			}
		}
	}
}

func TestDictLockedVisit_CallbackMayMutateTheDict(t *testing.T) {
	for _, n := range []int{3, 16, 30} {
		d := orderedDict(n)
		AsyncEnter()
		seen := 0
		d.ForEachEntry(func(key string, entry DictEntry) bool {
			seen++
			d.DelEntry(key)
			putString(d, "added-"+entry.Key.(String).Value, 1)
			return true
		})
		AsyncLeave()
		if seen != n || d.Len() != n {
			t.Fatalf("n=%d visited %d entries, dict holds %d; want %d and %d", n, seen, d.Len(), n, n)
		}
	}
}
