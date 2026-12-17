package runtime

import (
	"slices"
	"sync"
	"unsafe"
)

// A list's lock is found through its address; nothing else locks and no user code runs while it is held.
var listLocks [256]sync.Mutex

// AsyncActive reports whether async tasks or shared servers are live, which is when shared collections lock.
func AsyncActive() bool { return asyncActive() }

func (l *List) storeLock() *sync.Mutex {
	p := uintptr(unsafe.Pointer(l))
	mu := &listLocks[(p>>4^p>>12)%uintptr(len(listLocks))]
	mu.Lock()
	return mu
}

// Len reports the number of elements.
func (l *List) Len() int {
	if asyncActive() {
		return l.lenLocked()
	}
	return len(l.Elements)
}

func (l *List) lenLocked() int {
	mu := l.storeLock()
	n := len(l.Elements)
	mu.Unlock()
	return n
}

// At returns element i; ok is false when i is outside the list.
func (l *List) At(i int) (Value, bool) {
	if asyncActive() {
		return l.atLocked(i)
	}
	if uint(i) >= uint(len(l.Elements)) {
		return nil, false
	}
	return l.Elements[i], true
}

func (l *List) atLocked(i int) (Value, bool) {
	mu := l.storeLock()
	defer mu.Unlock()
	if uint(i) >= uint(len(l.Elements)) {
		return nil, false
	}
	return l.Elements[i], true
}

// Items returns the elements to read: the live slice, or a copy while locking is on.
func (l *List) Items() []Value {
	if asyncActive() {
		return l.itemsLocked()
	}
	return l.Elements
}

func (l *List) itemsLocked() []Value {
	mu := l.storeLock()
	out := slices.Clone(l.Elements)
	mu.Unlock()
	return out
}

// Snapshot returns the list to read from: the list itself, or a private copy while locking is on.
func (l *List) Snapshot() *List {
	if !asyncActive() {
		return l
	}
	mu := l.storeLock()
	out := &List{Elements: slices.Clone(l.Elements), Frozen: l.Frozen, ElementTypes: l.ElementTypes}
	mu.Unlock()
	CopyCollectionType(l, out)
	return out
}

func (l *List) Append(v Value) {
	if asyncActive() {
		l.appendLocked(v)
		return
	}
	l.Elements = append(l.Elements, v)
}

func (l *List) appendLocked(v Value) {
	mu := l.storeLock()
	l.Elements = append(l.Elements, v)
	mu.Unlock()
}

func (l *List) AppendAll(vs []Value) {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	l.Elements = append(l.Elements, vs...)
}

// SetAt stores v at i; it reports false when i is outside the list.
func (l *List) SetAt(i int, v Value) bool {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	if uint(i) >= uint(len(l.Elements)) {
		return false
	}
	l.Elements[i] = v
	return true
}

// InsertAt places v before index i, or at the end when the list is shorter.
func (l *List) InsertAt(i int, v Value) {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	i = max(0, min(i, len(l.Elements)))
	l.Elements = append(l.Elements, nil)
	copy(l.Elements[i+1:], l.Elements[i:])
	l.Elements[i] = v
}

// RemoveAt deletes element i and returns it; ok is false when i is outside the list.
func (l *List) RemoveAt(i int) (Value, bool) {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	if uint(i) >= uint(len(l.Elements)) {
		return nil, false
	}
	v := l.Elements[i]
	copy(l.Elements[i:], l.Elements[i+1:])
	last := len(l.Elements) - 1
	l.Elements[last] = nil
	l.Elements = l.Elements[:last]
	return v, true
}

// RemoveLast deletes the final element; ok is false on an empty list.
func (l *List) RemoveLast() (Value, bool) {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	last := len(l.Elements) - 1
	if last < 0 {
		return nil, false
	}
	v := l.Elements[last]
	l.Elements = l.Elements[:last]
	return v, true
}

func (l *List) Clear() {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	l.Elements = l.Elements[:0]
}

// Overwrite copies vs over the leading elements, as an in-place reorder does.
func (l *List) Overwrite(vs []Value) {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	copy(l.Elements, vs)
}

func (l *List) Reverse() {
	if asyncActive() {
		mu := l.storeLock()
		defer mu.Unlock()
	}
	slices.Reverse(l.Elements)
}
