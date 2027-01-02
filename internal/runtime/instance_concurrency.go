package runtime

import (
	"iter"
	"sync/atomic"
	"unsafe"
)

// asyncDepth counts live async tasks; while nonzero, field access locks so
// parallel goroutines can't trip Go's concurrent-map fatal. Zero (sequential)
// pays only an atomic load.
var asyncDepth atomic.Int64

// AsyncEnter must run on the parent goroutine before the task goroutine starts.
func AsyncEnter() {
	asyncDepth.Add(1)
	captureRisk.Add(1)
}

func AsyncLeave() {
	captureRisk.Add(-1)
	asyncDepth.Add(-1)
}

func asyncActive() bool { return asyncDepth.Load() > 0 }

// FieldShape is a fixed field layout shared by the instances of one class.
type FieldShape struct {
	names []string
	index map[string]int
}

// shapeScanLimit is the field count up to which a linear scan beats hashing.
const shapeScanLimit = 8

// NewFieldShape lays out names in order, keeping the first of any duplicate.
func NewFieldShape(names []string) *FieldShape {
	shape := &FieldShape{}
	seen := make(map[string]int, len(names))
	for _, name := range names {
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = len(shape.names)
		shape.names = append(shape.names, name)
	}
	if len(shape.names) > shapeScanLimit {
		shape.index = seen
	}
	return shape
}

// Index returns the slot of name, or -1.
func (s *FieldShape) Index(name string) int {
	if s.index != nil {
		if k, ok := s.index[name]; ok {
			return k
		}
		return -1
	}
	for k, n := range s.names {
		if n == name {
			return k
		}
	}
	return -1
}

// Len returns the number of slots.
func (s *FieldShape) Len() int { return len(s.names) }

// NewShapedInstance returns an empty instance whose shape's fields live in slots.
func NewShapedInstance(class *Class, shape *FieldShape) *Instance {
	switch len(shape.names) {
	case 1:
		return inlineInstance[[1]Value](class, shape)
	case 2:
		return inlineInstance[[2]Value](class, shape)
	case 3:
		return inlineInstance[[3]Value](class, shape)
	case 4:
		return inlineInstance[[4]Value](class, shape)
	case 5:
		return inlineInstance[[5]Value](class, shape)
	case 6:
		return inlineInstance[[6]Value](class, shape)
	case 7:
		return inlineInstance[[7]Value](class, shape)
	case 8:
		return inlineInstance[[8]Value](class, shape)
	}
	return &Instance{Class: class, shape: shape, slots: make([]Value, len(shape.names))}
}

// inlineInstance allocates an instance and its slots together; A is an array of one Value for each field.
func inlineInstance[A any](class *Class, shape *FieldShape) *Instance {
	made := &struct {
		Instance
		fields A
	}{}
	made.Class, made.shape = class, shape
	made.slots = unsafe.Slice((*Value)(unsafe.Pointer(&made.fields)), len(shape.names))
	return &made.Instance
}

// SlotOf returns the instance's shape and name's slot in it; k is -1 when name has no slot.
func (i *Instance) SlotOf(name string) (shape *FieldShape, k int) {
	if asyncActive() {
		i.mu.Lock()
		defer i.mu.Unlock()
	}
	if i.shape == nil {
		return nil, -1
	}
	return i.shape, i.shape.Index(name)
}

// GetSlot reads slot k of shape; ok is false when the instance no longer has that shape or the slot is empty.
func (i *Instance) GetSlot(shape *FieldShape, k int) (Value, bool) {
	if asyncActive() {
		i.mu.Lock()
		v, ok := i.getSlotLocked(shape, k)
		i.mu.Unlock()
		return v, ok
	}
	return i.getSlotLocked(shape, k)
}

func (i *Instance) getSlotLocked(shape *FieldShape, k int) (Value, bool) {
	if i.shape != shape || shape == nil {
		return nil, false
	}
	v := i.slots[k]
	return v, v != nil
}

// ReadSlot is GetSlot for a value that goes on a VM's stack.
func (i *Instance) ReadSlot(shape *FieldShape, k int) (VMValue, bool) {
	if asyncActive() {
		v, ok := i.GetSlot(shape, k)
		return VMValueFromValue(v), ok
	}
	if i.shape != shape || shape == nil {
		return VMValue{}, false
	}
	switch v := i.slots[k].(type) {
	case nil:
		return VMValue{}, false
	case SmallInt:
		return VMValue{Kind: VMKindSmallInt, I64: v.Value}, true
	case String, *Instance, *List:
		return VMValue{Kind: VMKindBoxed, Boxed: v}, true
	default:
		return VMValueFromValue(v), true
	}
}

// SetSlot writes slot k of shape; it reports false when the instance no longer has that shape.
func (i *Instance) SetSlot(shape *FieldShape, k int, value Value) bool {
	if asyncActive() {
		i.mu.Lock()
		ok := i.setSlotLocked(shape, k, value)
		i.mu.Unlock()
		return ok
	}
	return i.setSlotLocked(shape, k, value)
}

func (i *Instance) setSlotLocked(shape *FieldShape, k int, value Value) bool {
	if i.shape != shape || shape == nil || k < 0 {
		return false
	}
	i.slots[k] = value
	return true
}

// InitSlots fills a fresh shaped instance's slots from template; only valid before the instance is shared.
func (i *Instance) InitSlots(template []Value) {
	copy(i.slots, template)
}

// InitSlot sets one slot of a fresh shaped instance; only valid before the instance is shared.
func (i *Instance) InitSlot(k int, value Value) {
	i.slots[k] = value
}

// NewInstance returns an instance that owns fields; nil starts it empty.
func NewInstance(class *Class, fields map[string]Value) *Instance {
	if fields == nil {
		fields = map[string]Value{}
	}
	return &Instance{Class: class, fields: fields}
}

func (i *Instance) getFieldLocked(name string) (Value, bool) {
	if i.shape != nil {
		if k := i.shape.Index(name); k >= 0 {
			v := i.slots[k]
			return v, v != nil
		}
	}
	v, ok := i.fields[name]
	return v, ok
}

// GetField reads a field, locking only while async tasks are live.
func (i *Instance) GetField(name string) (Value, bool) {
	if asyncActive() {
		i.mu.Lock()
		v, ok := i.getFieldLocked(name)
		i.mu.Unlock()
		return v, ok
	}
	return i.getFieldLocked(name)
}

// Field returns a field's value, or nil when absent.
func (i *Instance) Field(name string) Value {
	v, _ := i.GetField(name)
	return v
}

// SetField writes a field, locking only while async tasks are live.
func (i *Instance) SetField(name string, value Value) {
	if asyncActive() {
		i.mu.Lock()
		i.setFieldLocked(name, value)
		i.mu.Unlock()
		return
	}
	i.setFieldLocked(name, value)
}

func (i *Instance) setFieldLocked(name string, value Value) {
	if i.shape != nil {
		if k := i.shape.Index(name); k >= 0 {
			i.slots[k] = value
			return
		}
	}
	if i.fields == nil {
		i.fields = map[string]Value{}
	}
	i.fields[name] = value
}

// HasField reports whether a field is present.
func (i *Instance) HasField(name string) bool {
	_, ok := i.GetField(name)
	return ok
}

// DeleteField removes a field.
func (i *Instance) DeleteField(name string) {
	if asyncActive() {
		i.mu.Lock()
		defer i.mu.Unlock()
	}
	if i.shape != nil {
		if k := i.shape.Index(name); k >= 0 {
			i.slots[k] = nil
			return
		}
	}
	delete(i.fields, name)
}

func (i *Instance) fieldCountLocked() int {
	n := len(i.fields)
	for _, v := range i.slots {
		if v != nil {
			n++
		}
	}
	return n
}

// FieldCount returns the number of fields.
func (i *Instance) FieldCount() int {
	if asyncActive() {
		i.mu.Lock()
		defer i.mu.Unlock()
	}
	return i.fieldCountLocked()
}

func (i *Instance) snapshotLocked() map[string]Value {
	out := make(map[string]Value, i.fieldCountLocked())
	for k, v := range i.slots {
		if v != nil {
			out[i.shape.names[k]] = v
		}
	}
	for k, v := range i.fields {
		out[k] = v
	}
	return out
}

// SnapshotFields copies the fields under the lock, so callers can range them
// without racing a writer or holding the lock across an interpreter callback.
func (i *Instance) SnapshotFields() map[string]Value {
	if asyncActive() {
		i.mu.Lock()
		defer i.mu.Unlock()
	}
	return i.snapshotLocked()
}

// Fields iterates the fields, over a snapshot while async tasks are live.
func (i *Instance) Fields() iter.Seq2[string, Value] {
	return func(yield func(string, Value) bool) {
		if asyncActive() {
			for name, value := range i.SnapshotFields() {
				if !yield(name, value) {
					return
				}
			}
			return
		}
		for k := 0; k < len(i.slots); k++ {
			if v := i.slots[k]; v != nil && !yield(i.shape.names[k], v) {
				return
			}
		}
		for name, value := range i.fields {
			if !yield(name, value) {
				return
			}
		}
	}
}

// unshapeLocked moves slot fields into the map so the map alone holds the state.
func (i *Instance) unshapeLocked() {
	if i.shape == nil {
		return
	}
	i.fields = i.snapshotLocked()
	i.shape, i.slots = nil, nil
}

// ReplaceFields makes fields the instance's field map.
func (i *Instance) ReplaceFields(fields map[string]Value) {
	if asyncActive() {
		i.mu.Lock()
		defer i.mu.Unlock()
	}
	i.shape, i.slots = nil, nil
	i.fields = fields
}

// SharedFieldMap returns the live field map, for state that must alias it.
func (i *Instance) SharedFieldMap() map[string]Value {
	if asyncActive() {
		i.mu.Lock()
		defer i.mu.Unlock()
	}
	i.unshapeLocked()
	return i.fields
}
