package transpilert

import (
	"fmt"
	"reflect"
)

// OrderedDict is an insertion-ordered map, matching Geblang's dict iteration order.
type OrderedDict[K comparable, V any] struct {
	keys   []K
	values map[K]V
	view   *dictView
}

// dictView lets a wider dict share a typed dict's storage, enforcing its key and value types on writes.
type dictView struct {
	src  AnyDict
	name string
}

// AnyDict is the key/value-type-erased surface every *OrderedDict[K, V] implements.
type AnyDict interface {
	Len() int
	AnyKeys() []any
	AnyGet(key any) (any, bool)
	dictName() string
	anyKeyOK(key any) bool
	anyValueOK(value any) bool
	anySet(key, value any)
	anyDelete(key any)
}

// NewOrderedDict returns an empty ordered dict.
func NewOrderedDict[K comparable, V any]() *OrderedDict[K, V] {
	return &OrderedDict[K, V]{values: make(map[K]V)}
}

// ViewDict shares src's storage under wider key/value types; name is src's declared type.
func ViewDict[K2 comparable, V2 any, K comparable, V any](src *OrderedDict[K, V], name string) *OrderedDict[K2, V2] {
	if src == nil {
		return nil
	}
	if same, ok := any(src).(*OrderedDict[K2, V2]); ok {
		return same
	}
	return &OrderedDict[K2, V2]{view: &dictView{src: src, name: name}}
}

// Set inserts or updates key; an existing key keeps its position.
func (d *OrderedDict[K, V]) Set(key K, value V) {
	if d.view != nil {
		d.view.set(any(key), any(value))
		return
	}
	if _, ok := d.values[key]; !ok {
		d.keys = append(d.keys, key)
	}
	d.values[key] = value
}

// Get returns the value for key and whether it was present.
func (d *OrderedDict[K, V]) Get(key K) (V, bool) {
	if d.view != nil {
		v, ok := d.view.src.AnyGet(any(key))
		out, _ := fromAny[V](v)
		return out, ok
	}
	v, ok := d.values[key]
	return v, ok
}

// GetAny returns the value for key, or null when the key is missing.
func (d *OrderedDict[K, V]) GetAny(key K) any {
	v, ok := d.Get(key)
	if !ok {
		return nil
	}
	return v
}

// GetPtr returns a pointer to the value for key, or nil when the key is missing.
func (d *OrderedDict[K, V]) GetPtr(key K) *V {
	v, ok := d.Get(key)
	if !ok {
		return nil
	}
	return &v
}

// MustGet raises the interpreter's error for a missing key read at a non-nullable consumer.
func (d *OrderedDict[K, V]) MustGet(key K, class, message string) V {
	v, ok := d.Get(key)
	if !ok {
		panic(&Error{Class: class, Message: message, Parents: []string{"Error"}})
	}
	return v
}

// MissingKeyUnsupported is deliberately not an *Error so a typed catch cannot hide it.
type MissingKeyUnsupported struct{ Key any }

func (m MissingKeyUnsupported) Error() string {
	return fmt.Sprintf("geblang --native: dict key %v is missing and its null value cannot be represented at this read; guard it with hasKey() or ?? or build with 'geblang build'", m.Key)
}

// GetPresent returns the value for key and fails loudly when it is missing.
func (d *OrderedDict[K, V]) GetPresent(key K) V {
	v, ok := d.Get(key)
	if !ok {
		panic(MissingKeyUnsupported{Key: key})
	}
	return v
}

// Delete removes key, preserving the order of the remaining keys.
func (d *OrderedDict[K, V]) Delete(key K) {
	if d.view != nil {
		d.view.src.anyDelete(any(key))
		return
	}
	if _, ok := d.values[key]; !ok {
		return
	}
	delete(d.values, key)
	for i, k := range d.keys {
		if k == key {
			d.keys = append(d.keys[:i], d.keys[i+1:]...)
			break
		}
	}
}

// Len returns the number of entries.
func (d *OrderedDict[K, V]) Len() int {
	if d.view != nil {
		return d.view.src.Len()
	}
	return len(d.keys)
}

// Keys returns the keys in insertion order.
func (d *OrderedDict[K, V]) Keys() []K {
	if d.view != nil {
		return fromAnySlice[K](d.view.src.AnyKeys())
	}
	out := make([]K, len(d.keys))
	copy(out, d.keys)
	return out
}

// Values returns the values in insertion order.
func (d *OrderedDict[K, V]) Values() []V {
	if d.view == nil {
		out := make([]V, len(d.keys))
		for i, k := range d.keys {
			out[i] = d.values[k]
		}
		return out
	}
	keys := d.Keys()
	out := make([]V, len(keys))
	for i, k := range keys {
		out[i], _ = d.Get(k)
	}
	return out
}

// KeyList returns the keys in insertion order as a new list.
func (d *OrderedDict[K, V]) KeyList() *List[K] { return NewList(d.Keys()) }

// ValueList returns the values in insertion order as a new list.
func (d *OrderedDict[K, V]) ValueList() *List[V] { return NewList(d.Values()) }

// ItemList returns the [key, value] pairs in insertion order.
func (d *OrderedDict[K, V]) ItemList() *List[*List[any]] {
	keys := d.Keys()
	out := make([]*List[any], len(keys))
	for i, k := range keys {
		v, _ := d.Get(k)
		out[i] = NewList([]any{k, v})
	}
	return NewList(out)
}

// Entries calls fn for each key/value in insertion order; stops if fn returns false.
func (d *OrderedDict[K, V]) Entries(fn func(key K, value V) bool) {
	if d.view == nil {
		for _, k := range d.keys {
			if !fn(k, d.values[k]) {
				return
			}
		}
		return
	}
	for _, k := range d.Keys() {
		v, _ := d.Get(k)
		if !fn(k, v) {
			return
		}
	}
}

// AnyDict implementation.

func (d *OrderedDict[K, V]) AnyKeys() []any { return toAnySlice(d.Keys()) }

func (d *OrderedDict[K, V]) AnyGet(key any) (any, bool) {
	if d.view != nil {
		return d.view.src.AnyGet(key)
	}
	k, ok := fromAny[K](key)
	if !ok {
		return nil, false
	}
	v, ok := d.values[k]
	if !ok {
		return nil, false
	}
	return any(v), true
}

func (d *OrderedDict[K, V]) dictName() string {
	if d.view != nil {
		return d.view.name
	}
	return d.staticName()
}

func (*OrderedDict[K, V]) staticName() string {
	return "dict<" + goTypeGbName(reflect.TypeFor[K]()) + ", " + goTypeGbName(reflect.TypeFor[V]()) + ">"
}

func (d *OrderedDict[K, V]) anyKeyOK(key any) bool {
	if d.view != nil {
		return d.view.src.anyKeyOK(key)
	}
	_, ok := fromAny[K](key)
	return ok && key != nil
}

func (d *OrderedDict[K, V]) anyValueOK(value any) bool {
	if d.view != nil {
		return d.view.src.anyValueOK(value)
	}
	_, ok := fromAny[V](value)
	return ok
}

func (d *OrderedDict[K, V]) anySet(key, value any) {
	k, _ := fromAny[K](key)
	v, _ := fromAny[V](value)
	d.Set(k, v)
}

func (d *OrderedDict[K, V]) anyDelete(key any) {
	if k, ok := fromAny[K](key); ok {
		d.Delete(k)
	}
}

func (v *dictView) set(key, value any) {
	if !v.src.anyKeyOK(key) {
		panic(&Error{Class: "TypeError", Message: "cannot use " + gbTypeName(key) + " key in " + v.name, Parents: []string{"Error"}})
	}
	if !v.src.anyValueOK(value) {
		panic(&Error{Class: "TypeError", Message: "cannot assign " + gbTypeName(value) + " to " + v.name, Parents: []string{"Error"}})
	}
	v.src.anySet(key, value)
}

// AsAnyDict shares an any-held dict as a dict<string, any>, viewing a typed string-keyed dict.
func AsAnyDict(v any) (*OrderedDict[string, any], bool) {
	switch x := v.(type) {
	case *OrderedDict[string, any]:
		return x, true
	case AnyDict:
		if reflect.ValueOf(x).IsNil() {
			return nil, true
		}
		if !x.anyKeyOK("") {
			return nil, false
		}
		return &OrderedDict[string, any]{view: &dictView{src: x, name: x.dictName()}}, true
	}
	return nil, false
}
