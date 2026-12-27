package runtime

import (
	"iter"
	"sort"
	"sync"
	"unsafe"
)

// Sets are values whose copies share one map, so their lock is found through the map's address.
var setLocks [64]sync.Mutex

// lockStore locks the set's storage while async tasks or shared servers run; the result is the lock to release, or nil.
func (s Set) lockStore() *sync.Mutex {
	if s.Elements == nil || !asyncActive() {
		return nil
	}
	p := *(*uintptr)(unsafe.Pointer(&s.Elements))
	mu := &setLocks[(p>>6)%uintptr(len(setLocks))]
	mu.Lock()
	return mu
}

// Len reports the number of elements.
func (s Set) Len() int {
	if mu := s.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	return len(s.Elements)
}

// Lookup returns the entry stored under key.
func (s Set) Lookup(key string) (SetEntry, bool) {
	if mu := s.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	e, ok := s.Elements[key]
	return e, ok
}

func (s Set) Put(key string, e SetEntry) {
	if mu := s.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	s.Elements[key] = e
}

func (s Set) Delete(key string) {
	if mu := s.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	delete(s.Elements, key)
}

func (s Set) Clear() {
	if mu := s.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	clear(s.Elements)
}

// CopyEntries returns a fresh map holding the set's entries.
func (s Set) CopyEntries() map[string]SetEntry {
	if mu := s.lockStore(); mu != nil {
		defer mu.Unlock()
	}
	out := make(map[string]SetEntry, len(s.Elements))
	for k, e := range s.Elements {
		out[k] = e
	}
	return out
}

// All iterates the entries; while locking is on it walks a snapshot, so the loop body may modify the set.
func (s Set) All() iter.Seq2[string, SetEntry] {
	return func(yield func(string, SetEntry) bool) {
		if mu := s.lockStore(); mu != nil {
			keys := make([]string, 0, len(s.Elements))
			entries := make([]SetEntry, 0, len(s.Elements))
			for k, e := range s.Elements {
				keys = append(keys, k)
				entries = append(entries, e)
			}
			mu.Unlock()
			for i, k := range keys {
				if !yield(k, entries[i]) {
					return
				}
			}
			return
		}
		for k, e := range s.Elements {
			if !yield(k, e) {
				return
			}
		}
	}
}

// Snapshot returns the set to read from: the set itself, or a private copy while locking is on.
func (s Set) Snapshot() Set {
	if s.Elements == nil || !asyncActive() {
		return s
	}
	out := s
	out.Elements = s.CopyEntries()
	return out
}

func (s Set) sortedKeys() []string {
	keys := make([]string, 0, len(s.Elements))
	for key := range s.Elements {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// SortedEntries returns the keys in order with their entries, all read at one moment.
func (s Set) SortedEntries() ([]string, []SetEntry) {
	s = s.Snapshot()
	keys := s.sortedKeys()
	entries := make([]SetEntry, len(keys))
	for i, key := range keys {
		entries[i] = s.Elements[key]
	}
	return keys, entries
}

// SetValues returns the elements in the order a loop visits them.
func SetValues(s Set) []Value {
	s = s.Snapshot()
	keys := s.sortedKeys()
	values := make([]Value, len(keys))
	for i, key := range keys {
		values[i] = s.Elements[key].Value
	}
	return values
}
