package runtime

import "sync"

// requestExports makes a request's copies of a program module's exports, each on first read.
type requestExports struct {
	source *Module
	via    LazyCopier
	mu     sync.Mutex
	copies map[string]Value
}

func (r *requestExports) get(name string) (Value, bool) {
	value, ok := r.source.ExportedValue(name)
	if !ok || CopiesAsIs(value) {
		return value, ok
	}
	r.mu.Lock()
	copied, done := r.copies[name]
	r.mu.Unlock()
	if done {
		return copied, true
	}
	copied = r.via.CopyLazy(value)
	r.mu.Lock()
	defer r.mu.Unlock()
	if first, done := r.copies[name]; done {
		return first, true
	}
	if r.copies == nil {
		r.copies = map[string]Value{}
	}
	r.copies[name] = copied
	return copied, true
}

// heldExport is ExportedValue without making a copy, for a copy already under way.
func (v *Module) heldExport(name string) Value {
	if v.request == nil {
		return v.Exports[name]
	}
	v.request.mu.Lock()
	copied, done := v.request.copies[name]
	v.request.mu.Unlock()
	if done {
		return copied
	}
	return v.request.source.heldExport(name)
}

// ExportedValue returns what an export held when the module finished loading; a variable's current value is read through Vars.
func (v *Module) ExportedValue(name string) (Value, bool) {
	if v.request != nil {
		return v.request.get(name)
	}
	value, ok := v.Exports[name]
	return value, ok
}

func (v *Module) HasExport(name string) bool {
	_, ok := v.Program().Exports[name]
	return ok
}

// ExportNames lists the exports in no particular order.
func (v *Module) ExportNames() []string {
	exports := v.Program().Exports
	names := make([]string, 0, len(exports))
	for name := range exports {
		names = append(names, name)
	}
	return names
}

// Program is the module a request's copy was made from, or v itself.
func (v *Module) Program() *Module {
	for v.request != nil {
		v = v.request.source
	}
	return v
}
