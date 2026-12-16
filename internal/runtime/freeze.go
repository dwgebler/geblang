package runtime

import "reflect"

// FreezeShallowCopy returns a frozen shallow copy, leaving the original
// mutable. Backs `const` parameters; primitives are returned unchanged.
func FreezeShallowCopy(v Value) Value {
	switch val := v.(type) {
	case *List:
		elems := make([]Value, len(val.Elements))
		copy(elems, val.Elements)
		return PreserveCollectionType(val, &List{Elements: elems, Frozen: true, ElementTypes: append([]string(nil), val.ElementTypes...)})
	case Dict:
		frozen := NewDictHint(val.Len())
		val.ForEachEntry(func(k string, e DictEntry) bool {
			frozen.PutEntry(k, e)
			return true
		})
		frozen.Frozen = true
		CopyCollectionType(val, frozen)
		if val.dictHeader != nil {
			frozen.ElementTypes = append([]string(nil), val.ElementTypes...)
		}
		return frozen
	case Set:
		elements := make(map[string]SetEntry, len(val.Elements))
		for k, e := range val.Elements {
			elements[k] = e
		}
		frozen := NewSet(elements)
		frozen.Frozen = true
		frozen.ElementTypes = append([]string(nil), val.ElementTypes...)
		return PreserveCollectionType(val, frozen)
	case *Instance:
		if val == nil {
			return v
		}
		frozen := NewInstance(val.Class, val.SnapshotFields())
		frozen.Frozen = true
		frozen.ExtraTypeNames = append([]string(nil), val.ExtraTypeNames...)
		if len(val.TypeBindings) > 0 {
			frozen.TypeBindings = make(map[string]string, len(val.TypeBindings))
			for name, bound := range val.TypeBindings {
				frozen.TypeBindings[name] = bound
			}
		}
		for name, locked := range val.LockedFields {
			if locked {
				frozen.LockField(name)
			}
		}
		if val.Err != nil {
			state := *val.Err
			if state.Object == val {
				state.Object = frozen
			}
			frozen.Err = &state
		}
		return frozen
	default:
		return v
	}
}

// ShallowFreeze returns v with Frozen set to true for mutable collection and
// instance types. Primitive types are already immutable; they are returned
// unchanged. The returned value shares internal data (slice / map) with the
// original, so mutations attempted through the original are blocked once it is
// also frozen.
func ShallowFreeze(v Value) Value {
	switch val := v.(type) {
	case *List:
		val.Frozen = true
		return val
	case Dict:
		val = val.copyHeader()
		val.Frozen = true
		return val
	case Set:
		val.Frozen = true
		return val
	case *Instance:
		if val != nil {
			val.Frozen = true
		}
		return val
	default:
		return v
	}
}

// DeepFreeze recursively freezes v and all mutable values nested within it.
// Collections are copied (keeping insertion order and element-type tags);
// instances are frozen in place. A cycle in v becomes the same cycle in the result.
func DeepFreeze(v Value) Value {
	out, _ := DeepFreezeChecked(v)
	return out
}

func DeepFreezeChecked(v Value) (Value, error) {
	w := &freezeWalk{done: map[any]Value{}}
	out := w.freeze(v)
	for i := len(w.keyed) - 1; i >= 0; i-- {
		if err := rekey(w.keyed[i]); err != nil {
			return out, err
		}
	}
	if w.tooDeep {
		return out, ErrValueTooDeep
	}
	return out, nil
}

// ElementKey computes the dict-key/set-element key; set by the native package, which owns key encoding.
var ElementKey func(Value) string

type freezeWalk struct {
	done    map[any]Value
	keyed   []Value
	depth   int
	tooDeep bool
}

// Freezing an instance changes its key from identity to value, so copied sets and dicts are rekeyed once every value is final.
// FrozenKeyCollisionMessage is raised when distinct instances become equal keys once frozen, rather than dropping one.
const FrozenKeyCollisionMessage = "freeze.deep: two dict keys or set elements become equal once frozen"

func rekey(v Value) error {
	if ElementKey == nil {
		return nil
	}
	collision := ClassifiedError{Class: "ValueError", Message: FrozenKeyCollisionMessage}
	switch c := v.(type) {
	case Set:
		entries := make([]SetEntry, 0, len(c.Elements))
		for _, e := range c.Elements {
			entries = append(entries, e)
		}
		clear(c.Elements)
		for _, e := range entries {
			key := ElementKey(e.Value)
			if _, taken := c.Elements[key]; taken {
				return collision
			}
			c.Elements[key] = e
		}
	case Dict:
		if c.HasOnlyStringKeys() {
			return nil
		}
		type pair struct {
			key   string
			entry DictEntry
		}
		pairs := make([]pair, 0, c.Len())
		c.ForEachEntry(func(k string, e DictEntry) bool {
			if e.Key != nil {
				k = ElementKey(e.Key)
			}
			pairs = append(pairs, pair{k, e})
			return true
		})
		c.Clear()
		for _, p := range pairs {
			if _, taken := c.GetEntry(p.key); taken {
				return collision
			}
			c.PutEntry(p.key, p.entry)
		}
	}
	return nil
}

// Each copy is registered before its contents are filled, so a reference back to it resolves to the copy.
func (w *freezeWalk) freeze(v Value) Value {
	if w.depth >= MaxValueDepth {
		w.tooDeep = true
		return v
	}
	w.depth++
	out := w.freezeAt(v)
	w.depth--
	return out
}

func (w *freezeWalk) freezeAt(v Value) Value {
	done := w.done
	switch val := v.(type) {
	case *List:
		if val == nil {
			return v
		}
		if out, ok := done[val]; ok {
			return out
		}
		frozen := &List{Elements: make([]Value, len(val.Elements)), Frozen: true, ElementTypes: append([]string(nil), val.ElementTypes...)}
		out := PreserveCollectionType(val, frozen)
		done[val] = out
		for i, e := range val.Elements {
			frozen.Elements[i] = w.freeze(e)
		}
		return out
	case Dict:
		id := dictIdentity(val)
		if id != 0 {
			if out, ok := done[id]; ok {
				return out
			}
		}
		frozen := NewDictHint(val.Len())
		frozen.Frozen = true
		CopyCollectionType(val, frozen)
		if val.dictHeader != nil {
			frozen.ElementTypes = append([]string(nil), val.ElementTypes...)
		}
		if id != 0 {
			done[id] = frozen
		}
		w.keyed = append(w.keyed, frozen)
		val.ForEachEntry(func(k string, entry DictEntry) bool {
			key := entry.Key
			if key != nil {
				key = w.freeze(key)
			}
			frozen.PutEntry(k, DictEntry{Key: key, Value: w.freeze(entry.Value)})
			return true
		})
		return frozen
	case Set:
		var id uintptr
		if val.Elements != nil {
			id = reflect.ValueOf(val.Elements).Pointer()
			if out, ok := done[id]; ok {
				return out
			}
		}
		frozen := NewSet(make(map[string]SetEntry, len(val.Elements)))
		frozen.Frozen = true
		frozen.ElementTypes = append([]string(nil), val.ElementTypes...)
		out := PreserveCollectionType(val, frozen)
		if id != 0 {
			done[id] = out
		}
		w.keyed = append(w.keyed, out)
		for k, entry := range val.Elements {
			frozen.Elements[k] = SetEntry{Value: w.freeze(entry.Value)}
		}
		return out
	case *Instance:
		if val == nil {
			return v
		}
		if _, ok := done[val]; ok {
			return val
		}
		done[val] = val
		for k, fv := range val.SnapshotFields() {
			val.SetField(k, w.freeze(fv))
		}
		val.Frozen = true
		return val
	default:
		return v
	}
}

// IsDeepFrozen reports whether v can never change: a primitive, or a frozen
// collection or instance whose every nested value is itself deeply frozen.
// Such a value is safe to share between concurrent tasks without copying.
// Callables, cells, modules and native handles are conservatively treated as
// mutable because they can reach state outside the value.
func IsDeepFrozen(v Value) bool {
	return isDeepFrozen(v, map[any]bool{}, 0)
}

func isDeepFrozen(v Value, seen map[any]bool, depth int) bool {
	if depth >= MaxValueDepth {
		return false
	}
	switch val := v.(type) {
	case nil, Null, Bool, Int, SmallInt, Float, Decimal, String, Bytes:
		return true
	case *List:
		if val == nil || !val.Frozen {
			return false
		}
		if seen[val] {
			return true
		}
		seen[val] = true
		for _, e := range val.Elements {
			if !isDeepFrozen(e, seen, depth+1) {
				return false
			}
		}
		return true
	case Dict:
		if val.dictHeader == nil || !val.Frozen {
			return false
		}
		if id := dictIdentity(val); id != 0 {
			if seen[id] {
				return true
			}
			seen[id] = true
		}
		ok := true
		val.ForEachEntry(func(_ string, entry DictEntry) bool {
			ok = isDeepFrozen(entry.Key, seen, depth+1) && isDeepFrozen(entry.Value, seen, depth+1)
			return ok
		})
		return ok
	case Set:
		if !val.Frozen {
			return false
		}
		for _, entry := range val.Elements {
			if !isDeepFrozen(entry.Value, seen, depth+1) {
				return false
			}
		}
		return true
	case *Instance:
		if val == nil || !val.Frozen {
			return false
		}
		if seen[val] {
			return true
		}
		seen[val] = true
		for _, fv := range val.Fields() {
			if !isDeepFrozen(fv, seen, depth+1) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// IsFrozen returns true if v is frozen or is a primitive (always immutable).
func IsFrozen(v Value) bool {
	switch val := v.(type) {
	case *List:
		return val.Frozen
	case Dict:
		return val.dictHeader != nil && val.Frozen
	case Set:
		return val.Frozen
	case *Instance:
		return val != nil && val.Frozen
	case Null, Bool, Int, SmallInt, Float, Decimal, String, Bytes:
		return true
	default:
		return true
	}
}

// FreezesInstances reports whether class or any ancestor is @immutable.
func FreezesInstances(class *Class) bool {
	for c := class; c != nil; c = c.Parent {
		if c.Immutable {
			return true
		}
	}
	return false
}
