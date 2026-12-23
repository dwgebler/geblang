package runtime

import (
	"reflect"
	"sort"
)

// CopyHooks lets a backend finish the instances a clone.deep or deepCopy() made.
type CopyHooks struct {
	// Inspect reports whether copies of sample's class run __clone and are tracked for destruction.
	Inspect func(sample *Instance) (hook, destructible bool)
	// Invoke runs copy's __clone hook, passing original when the hook takes it.
	Invoke func(copy, original *Instance) error
	// Track registers a copy for the destructor sweep.
	Track func(copy *Instance)
}

type copyClassInfo struct {
	hook, destructible bool
}

type copiedInstance struct {
	original, copy *Instance
	info           copyClassInfo
}

// DeepCopy is CloneValue that runs __clone hooks and tracks destructible copies; a hook error discards the copy.
func DeepCopy(value Value, hooks *CopyHooks) (Value, error) {
	state := newCloneState()
	state.shareTypes = true
	state.keepInstanceFrozen = true
	state.hooks = hooks
	copied := state.cloneValue(value)
	if state.tooDeep {
		return nil, ErrValueTooDeep
	}
	if len(state.copied) == 0 {
		return copied, nil
	}
	pending := state.copied
	if len(pending) > 1 {
		pending = finishOrder(copied, pending)
	}
	for _, entry := range pending {
		if !entry.info.hook {
			continue
		}
		if err := runCloneHook(hooks, entry); err != nil {
			return nil, err
		}
	}
	if hooks.Track != nil {
		for _, entry := range pending {
			if entry.info.destructible {
				hooks.Track(entry.copy)
			}
		}
	}
	return copied, nil
}

// runCloneHook opens the copy's immutability for the hook, as a constructor does, and relocks it after.
func runCloneHook(hooks *CopyHooks, entry copiedInstance) error {
	instance := entry.copy
	frozen, locked := instance.Frozen, instance.LockedFields
	instance.Frozen, instance.LockedFields = false, nil
	err := hooks.Invoke(instance, entry.original)
	instance.Frozen, instance.LockedFields = frozen, locked
	return err
}

func (s *cloneState) noteCopy(original, copy *Instance) {
	if s.hooks == nil || s.hooks.Inspect == nil || original.Class == nil {
		return
	}
	info, ok := s.lastCopyInfo, original.Class == s.lastCopyClass
	if !ok {
		info, ok = s.copyClasses[original.Class]
	}
	if !ok {
		info.hook, info.destructible = s.hooks.Inspect(original)
		if s.copyClasses == nil {
			s.copyClasses = map[*Class]copyClassInfo{}
		}
		s.copyClasses[original.Class] = info
	}
	s.lastCopyClass, s.lastCopyInfo = original.Class, info
	if info.hook || info.destructible {
		s.copied = append(s.copied, copiedInstance{original: original, copy: copy, info: info})
	}
}

// finishOrder sorts copies depth-first, children before the objects holding them; copies reached only through closures go last.
func finishOrder(root Value, copied []copiedInstance) []copiedInstance {
	byCopy := make(map[*Instance]int, len(copied))
	for i, entry := range copied {
		byCopy[entry.copy] = i
	}
	walk := &finishWalk{seen: map[any]bool{}, byCopy: byCopy}
	walk.visit(root)
	ordered := make([]copiedInstance, 0, len(copied))
	placed := make([]bool, len(copied))
	for _, i := range walk.order {
		ordered = append(ordered, copied[i])
		placed[i] = true
	}
	for i, entry := range copied {
		if !placed[i] {
			ordered = append(ordered, entry)
		}
	}
	return ordered
}

type finishWalk struct {
	seen   map[any]bool
	byCopy map[*Instance]int
	order  []int
}

func (w *finishWalk) visit(value Value) {
	switch value := value.(type) {
	case *List:
		if value == nil || w.seen[value] {
			return
		}
		w.seen[value] = true
		for _, element := range value.Items() {
			w.visit(element)
		}
	case Dict:
		id := dictIdentity(value)
		if id == 0 || w.seen[id] {
			return
		}
		w.seen[id] = true
		value.ForEachEntry(func(_ string, entry DictEntry) bool {
			w.visit(entry.Key)
			w.visit(entry.Value)
			return true
		})
	case Set:
		if value.Elements == nil {
			return
		}
		id := reflect.ValueOf(value.Elements).Pointer()
		if w.seen[id] {
			return
		}
		w.seen[id] = true
		keys := make([]string, 0, value.Len())
		for key := range value.All() {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			w.visit(value.Entry(key).Value)
		}
	case EnumVariant:
		for _, field := range value.Fields {
			w.visit(field)
		}
	case Function:
		if value.Rebinding != nil {
			w.visit(value.Rebinding.Receiver)
		}
	case DecoratorTarget:
		w.visit(value.Callable)
	case *Instance:
		if value == nil || w.seen[value] {
			return
		}
		w.seen[value] = true
		fields := value.SnapshotFields()
		names := make([]string, 0, len(fields))
		for name := range fields {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			w.visit(fields[name])
		}
		if i, ok := w.byCopy[value]; ok {
			w.order = append(w.order, i)
		}
	}
}
