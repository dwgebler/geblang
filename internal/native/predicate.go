package native

import (
	"fmt"
	"iter"
	"math"
	"math/big"
	"strconv"

	"geblang/internal/runtime"
)

// PredicateResult reads a predicate callback's result; anything but a bool is a TypeError on both backends.
func PredicateResult(method string, v runtime.Value) (bool, error) {
	if b, ok := v.(runtime.Bool); ok {
		return b.Value, nil
	}
	return false, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s predicate must return bool, got %s", method, v.TypeName())}
}

// Matcher matches values as == does: by hashed key where == is structural, by Equal where __eq, NaN or a cycle decides.
type Matcher struct {
	Equal func(a, b runtime.Value) (bool, error)
	HasEq func(*runtime.Instance) bool
}

type MatchIndex struct {
	matcher Matcher
	keyed   map[string]int
	scanned []int
	Values  []runtime.Value
}

func (m Matcher) NewIndex() *MatchIndex {
	return &MatchIndex{matcher: m, keyed: map[string]int{}}
}

// Insert adds v without looking for an equal value already held.
func (x *MatchIndex) Insert(v runtime.Value) {
	i := len(x.Values)
	x.Values = append(x.Values, v)
	if key, ok := x.matcher.key(v); ok {
		if _, held := x.keyed[key]; !held {
			x.keyed[key] = i
		}
		return
	}
	x.scanned = append(x.scanned, i)
}

// Find returns the index of the first held value v equals, or -1.
func (x *MatchIndex) Find(v runtime.Value) (int, error) {
	key, hashable := x.matcher.key(v)
	if hashable {
		if i, ok := x.keyed[key]; ok {
			return i, nil
		}
		for _, i := range x.scanned {
			if eq, err := x.matcher.Equal(v, x.Values[i]); err != nil || eq {
				return i, err
			}
		}
		return -1, nil
	}
	for i, held := range x.Values {
		if eq, err := x.matcher.Equal(v, held); err != nil || eq {
			return i, err
		}
	}
	return -1, nil
}

// Add returns the index of the value v equals, inserting v when none is held.
func (x *MatchIndex) Add(v runtime.Value) (int, bool, error) {
	i, err := x.Find(v)
	if err != nil || i >= 0 {
		return i, false, err
	}
	x.Insert(v)
	return len(x.Values) - 1, true, nil
}

func (m Matcher) key(v runtime.Value) (string, bool) {
	k := matchKeyer{hasEq: m.HasEq}
	key := k.key(v)
	return key, !k.unhashable
}

type matchKeyer struct {
	hasEq      func(*runtime.Instance) bool
	unhashable bool
	path       containerPath
}

func (m *matchKeyer) key(v runtime.Value) string {
	if m.unhashable {
		return ""
	}
	switch n := v.(type) {
	case runtime.SmallInt:
		return "N" + strconv.FormatInt(n.Value, 10)
	case runtime.Int:
		return "N" + n.Value.String()
	case runtime.Decimal:
		return "N" + n.Value.RatString()
	case runtime.Float:
		switch {
		case math.IsNaN(n.Value):
			m.unhashable = true
			return ""
		case math.IsInf(n.Value, 1):
			return "N+Inf"
		case math.IsInf(n.Value, -1):
			return "N-Inf"
		}
		return "N" + new(big.Rat).SetFloat64(n.Value).RatString()
	case *runtime.Instance:
		if m.hasEq != nil && m.hasEq(n) {
			m.unhashable = true
			return ""
		}
	case *runtime.List, runtime.Dict, runtime.EnumVariant:
	default:
		return valueKey(v, m.key)
	}
	cyclic, pushed := m.path.enter(v)
	if cyclic {
		m.unhashable = true
		return ""
	}
	if pushed {
		defer m.path.leave()
	}
	if instance, ok := v.(*runtime.Instance); ok {
		return instanceFieldsKey(instance, m.key)
	}
	return valueKey(v, m.key)
}

// Frequencies counts values by == equality, keyed by each group's first value.
func (m Matcher) Frequencies(values []runtime.Value) (runtime.Dict, error) {
	index, counts, err := m.group(values)
	if err != nil {
		return runtime.Dict{}, err
	}
	entries := map[string]runtime.DictEntry{}
	order := make([]string, 0, len(index.Values))
	for i, value := range index.Values {
		key, err := DictKeyChecked(value)
		if err != nil {
			return runtime.Dict{}, err
		}
		if _, held := entries[key]; !held {
			order = append(order, key)
		}
		entries[key] = runtime.DictEntry{Key: value, Value: runtime.NewInt64(int64(counts[i]))}
	}
	return runtime.DictFromEntries(entries, &order), nil
}

// GroupBy groups values under the key keyOf returns, in first-occurrence order of the keys.
func GroupBy(values iter.Seq2[int, runtime.Value], keyOf func(runtime.Value) (runtime.Value, error)) (runtime.Dict, error) {
	entries := map[string]runtime.DictEntry{}
	order := []string{}
	for _, value := range values {
		key, err := keyOf(value)
		if err != nil {
			return runtime.Dict{}, err
		}
		dk, err := DictKeyChecked(key)
		if err != nil {
			return runtime.Dict{}, err
		}
		existing, held := entries[dk]
		if !held {
			existing = runtime.DictEntry{Key: key, Value: &runtime.List{}}
			order = append(order, dk)
		}
		existing.Value = &runtime.List{Elements: append(existing.Value.(*runtime.List).Elements, value)}
		entries[dk] = existing
	}
	return runtime.DictFromEntries(entries, &order), nil
}

// ListMethod answers frequencies, mode, difference or intersection for list; other is nil for the first two.
func (m Matcher) ListMethod(name string, list, other *runtime.List) (runtime.Value, error) {
	held := list.Hold()
	defer held.Release()
	switch name {
	case "frequencies":
		return m.Frequencies(held.Items)
	case "mode":
		return m.Mode(held.Items)
	}
	others := other.Hold()
	defer others.Release()
	kept, err := m.Filter(held.Items, held.Items, others.Items, name == "intersection")
	if err != nil {
		return nil, err
	}
	return &runtime.List{Elements: kept}, nil
}

// Mode returns the first most frequent value by == equality, or null for no values.
func (m Matcher) Mode(values []runtime.Value) (runtime.Value, error) {
	if len(values) == 0 {
		return runtime.Null{}, nil
	}
	index, counts, err := m.group(values)
	if err != nil {
		return nil, err
	}
	best := 0
	for i, count := range counts {
		if count > counts[best] {
			best = i
		}
	}
	return index.Values[best], nil
}

func (m Matcher) group(values []runtime.Value) (*MatchIndex, []int, error) {
	index := m.NewIndex()
	var counts []int
	for _, value := range values {
		i, added, err := index.Add(value)
		if err != nil {
			return nil, nil, err
		}
		if added {
			counts = append(counts, 0)
		}
		counts[i]++
	}
	return index, counts, nil
}

// Filter keeps values[i] whose keys[i] equals some member of others when keep is true, or none when false.
func (m Matcher) Filter(values, keys, others []runtime.Value, keep bool) ([]runtime.Value, error) {
	index := m.NewIndex()
	for _, other := range others {
		index.Insert(other)
	}
	var result []runtime.Value
	for i, value := range values {
		found, err := index.Find(keys[i])
		if err != nil {
			return nil, err
		}
		if (found >= 0) == keep {
			result = append(result, value)
		}
	}
	return result, nil
}
