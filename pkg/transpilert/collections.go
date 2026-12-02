package transpilert

import (
	"slices"
	"sort"
	"strings"
)

// Join renders each element with Show and joins them with sep, matching the
// interpreter's list.join (concatenate as strings).
func Join[T any](l *List[T], sep string) string {
	xs := l.Items()
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = Show(x)
	}
	return strings.Join(parts, sep)
}

// Typed adapters for Geblang's list higher-order methods; callbacks are Go funcs.

// Map applies fn to each element, returning a new slice.
func Map[T, R any](l *List[T], fn func(T) R) *List[R] {
	xs := l.Items()
	out := make([]R, len(xs))
	for i, x := range xs {
		out[i] = fn(x)
	}
	return NewList(out)
}

// Filter keeps elements for which fn reports true.
func Filter[T any](l *List[T], fn func(T) bool) *List[T] {
	out := []T{}
	for _, x := range l.Items() {
		if fn(x) {
			out = append(out, x)
		}
	}
	return NewList(out)
}

// Reduce folds xs left-to-right starting from init.
func Reduce[T, A any](l *List[T], fn func(A, T) A, init A) A {
	acc := init
	for _, x := range l.Items() {
		acc = fn(acc, x)
	}
	return acc
}

// Find returns the first element matching fn, or nil (Geblang null) on a miss.
func Find[T any](l *List[T], fn func(T) bool) any {
	for _, x := range l.Items() {
		if fn(x) {
			return x
		}
	}
	return nil
}

// FindLast returns the last element matching fn, or nil on a miss.
func FindLast[T any](l *List[T], fn func(T) bool) any {
	xs := l.Items()
	for i := len(xs) - 1; i >= 0; i-- {
		if fn(xs[i]) {
			return xs[i]
		}
	}
	return nil
}

// AnyMatch reports whether any element matches fn.
func AnyMatch[T any](l *List[T], fn func(T) bool) bool {
	for _, x := range l.Items() {
		if fn(x) {
			return true
		}
	}
	return false
}

// AllMatch reports whether every element matches fn.
func AllMatch[T any](l *List[T], fn func(T) bool) bool {
	for _, x := range l.Items() {
		if !fn(x) {
			return false
		}
	}
	return true
}

// Count returns how many elements match fn.
func Count[T any](l *List[T], fn func(T) bool) int64 {
	var n int64
	for _, x := range l.Items() {
		if fn(x) {
			n++
		}
	}
	return n
}

// FlatMap maps each element to a slice and concatenates the results.
func FlatMap[T, R any](l *List[T], fn func(T) *List[R]) *List[R] {
	out := []R{}
	for _, x := range l.Items() {
		out = append(out, fn(x).Items()...)
	}
	return NewList(out)
}

// SortInPlaceCmp stably sorts *xs using a comparator. The comparator returns
// either a bool (less-than) or an int64 (three-way, less when < 0), matching
// the interpreter's sort callback contract; cmpLess adapts the result.
func SortInPlaceCmp[T any](l *List[T], less func(a, b T) bool) *List[T] {
	xs := slices.Clone(l.Items())
	sort.SliceStable(xs, func(i, j int) bool { return less(xs[i], xs[j]) })
	l.replace(xs)
	return l
}

// SortedCmp returns a copy sorted by the comparator.
func SortedCmp[T any](l *List[T], less func(a, b T) bool) *List[T] {
	return SortInPlaceCmp(l.Clone(), less)
}

// SortInPlaceBy stably sorts *xs by a selector key (ascending unless desc).
// Keys are compared via the natural ordering the interpreter uses.
func SortInPlaceBy[T any, K any](l *List[T], key func(T) K, less func(a, b K) bool, desc bool) *List[T] {
	xs := l.Items()
	keys := make([]K, len(xs))
	for i, x := range xs {
		keys[i] = key(x)
	}
	idx := make([]int, len(xs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		if desc {
			return less(keys[idx[b]], keys[idx[a]])
		}
		return less(keys[idx[a]], keys[idx[b]])
	})
	out := make([]T, len(xs))
	for i, j := range idx {
		out[i] = xs[j]
	}
	l.replace(out)
	return l
}
