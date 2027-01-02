package runtime

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"geblang/internal/ast"
)

type Binding struct {
	Value    Value
	Constant bool
	// Imported marks a name brought in by `from M import X`. Such a name is
	// immutable: it cannot be locally redeclared or overloaded. ImportSource
	// is "module.symbol", so re-importing the same symbol is idempotent.
	Imported     bool
	ImportSource string
	// Type is the declared annotation; nil for an untyped binding.
	Type *ast.TypeRef
	// Lazy marks Value as a *LazyCopy standing in for the value.
	Lazy bool
	// Pending reserves a nested function's name until its declaration runs.
	Pending bool
}

func (b Binding) settled() Binding {
	if b.Lazy {
		b.Value, b.Lazy = b.Value.(*LazyCopy).Settle(), false
	}
	return b
}

// Environment is the evaluator's lexical scope. The mutex guards
// concurrent access from async goroutines that share a closure
// environment with the parent evaluator. The first few bindings live
// in a fixed inline array - most scopes (call frames, blocks) hold a
// handful of names, so the common case allocates no map and looks up
// by short linear scan; larger scopes spill to the map.
type envEntry struct {
	name    string
	binding Binding
}

type Environment struct {
	mu           sync.RWMutex
	inline       [4]envEntry
	inlineCount  uint8
	local        atomic.Bool
	store        map[string]Binding
	typeBindings map[string]string
	typeAliases  map[string]*ast.TypeRef
	outer        *Environment
}

func NewEnvironment() *Environment {
	return &Environment{}
}

func NewEnclosedEnvironment(outer *Environment) *Environment {
	return &Environment{outer: outer.MarkShared()}
}

func NewLocalEnvironment() *Environment {
	env := &Environment{}
	env.local.Store(true)
	return env
}

func NewLocalEnclosedEnvironment(outer *Environment) *Environment {
	env := NewLocalEnvironment()
	env.outer = outer
	return env
}

// The owner publishes the entire lexical chain before another goroutine can use it.
func (e *Environment) MarkShared() *Environment {
	for env := e; env != nil; env = env.outer {
		if !env.local.Swap(false) {
			break
		}
	}
	return e
}

// ScopeContents are the bindings of one scope a waiting generator body put aside.
type ScopeContents struct {
	scope       *Environment
	inline      [4]envEntry
	inlineCount uint8
	store       map[string]Binding
	outer       *Environment
}

// PutAside empties the scopes from e outwards that no closure has captured and appends their contents to kept; the owner must not use them until TakeBackScopes.
func (e *Environment) PutAside(kept []ScopeContents) []ScopeContents {
	for env := e; env != nil && env.local.Load(); {
		kept = append(kept, ScopeContents{scope: env, inline: env.inline, inlineCount: env.inlineCount, store: env.store, outer: env.outer})
		outer := env.outer
		env.inline, env.inlineCount, env.store, env.outer = [4]envEntry{}, 0, nil, nil
		env = outer
	}
	return kept
}

// TakeBackScopes refills the scopes in kept and returns it emptied for reuse.
func TakeBackScopes(kept []ScopeContents) []ScopeContents {
	for i := range kept {
		c := &kept[i]
		c.scope.inline, c.scope.inlineCount, c.scope.store, c.scope.outer = c.inline, c.inlineCount, c.store, c.outer
	}
	clear(kept)
	return kept[:0]
}

func (e *Environment) readLock() bool {
	if e.local.Load() {
		return false
	}
	e.mu.RLock()
	return true
}

func (e *Environment) readUnlock(locked bool) {
	if locked {
		e.mu.RUnlock()
	}
}

func (e *Environment) writeLock() bool {
	if e.local.Load() {
		return false
	}
	e.mu.Lock()
	return true
}

func (e *Environment) writeUnlock(locked bool) {
	if locked {
		e.mu.Unlock()
	}
}

// Callers synchronize shared scopes or own the scope exclusively.
func (e *Environment) lookupLocked(name string) (Binding, bool) {
	for i := uint8(0); i < e.inlineCount; i++ {
		if e.inline[i].name == name {
			return e.inline[i].binding, true
		}
	}
	if e.store != nil {
		b, ok := e.store[name]
		return b, ok
	}
	return Binding{}, false
}

func (e *Environment) setLocked(name string, b Binding) {
	for i := uint8(0); i < e.inlineCount; i++ {
		if e.inline[i].name == name {
			e.inline[i].binding = b
			return
		}
	}
	if e.store != nil {
		if _, ok := e.store[name]; ok {
			e.store[name] = b
			return
		}
	}
	if int(e.inlineCount) < len(e.inline) {
		e.inline[e.inlineCount] = envEntry{name: name, binding: b}
		e.inlineCount++
		return
	}
	if e.store == nil {
		e.store = map[string]Binding{}
	}
	e.store[name] = b
}

func (e *Environment) deleteLocked(name string) bool {
	for i := uint8(0); i < e.inlineCount; i++ {
		if e.inline[i].name == name {
			last := e.inlineCount - 1
			e.inline[i] = e.inline[last]
			e.inline[last] = envEntry{}
			e.inlineCount = last
			return true
		}
	}
	if e.store != nil {
		if _, ok := e.store[name]; ok {
			delete(e.store, name)
			return true
		}
	}
	return false
}

// The visitor may publish the scope before iteration completes.
func (e *Environment) ForEachBinding(visit func(name string, b Binding)) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for i := uint8(0); i < e.inlineCount; i++ {
		if !e.inline[i].binding.Pending {
			visit(e.inline[i].name, e.inline[i].binding.settled())
		}
	}
	for name, b := range e.store {
		if !b.Pending {
			visit(name, b.settled())
		}
	}
}

func (e *Environment) bindingCountLocked() int {
	return int(e.inlineCount) + len(e.store)
}

func (e *Environment) Define(name string, value Value, constant bool) error {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	if _, exists := e.lookupLocked(name); exists {
		return fmt.Errorf("%q is already declared in this scope", name)
	}
	if constant {
		value = ShallowFreeze(value)
	}
	e.setLocked(name, Binding{Value: value, Constant: constant})
	return nil
}

// DefineTyped binds a name carrying its declared type for later reassignment checks.
func (e *Environment) DefineTyped(name string, value Value, constant bool, typ *ast.TypeRef) error {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	if _, exists := e.lookupLocked(name); exists {
		return fmt.Errorf("%q is already declared in this scope", name)
	}
	if constant {
		value = ShallowFreeze(value)
	}
	e.setLocked(name, Binding{Value: value, Constant: constant, Type: typ})
	return nil
}

// DeclaredType returns the declared type of the nearest binding for name.
func (e *Environment) DeclaredType(name string) *ast.TypeRef {
	for env := e; env != nil; {
		locked := env.readLock()
		binding, ok := env.lookupLocked(name)
		outer := env.outer
		env.readUnlock(locked)
		if ok {
			return binding.Type
		}
		env = outer
	}
	return nil
}

// DefineImported binds a from-imported name. Re-importing the same symbol is
// idempotent; any other existing binding (or a different import) is a clash.
func (e *Environment) DefineImported(name string, value Value, source string) error {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	if existing, exists := e.lookupLocked(name); exists && !(existing.Imported && existing.ImportSource == source) {
		return fmt.Errorf("%q is already declared in this scope", name)
	}
	e.setLocked(name, Binding{Value: value, Constant: true, Imported: true, ImportSource: source})
	return nil
}

// DeclarePendingFunction reserves name in this scope so lookups stop here until DefineFunction binds it.
func (e *Environment) DeclarePendingFunction(name string) {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	e.setLocked(name, Binding{Value: Null{}, Constant: true, Pending: true})
}

func (e *Environment) DefineFunction(name string, fn Function) error {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	if binding, exists := e.lookupLocked(name); exists && !binding.Pending {
		if binding.Imported {
			return fmt.Errorf("%q is already declared in this scope", name)
		}
		binding = binding.settled()
		switch value := binding.Value.(type) {
		case Function:
			e.setLocked(name, Binding{Value: OverloadedFunction{Name: name, Overloads: []Function{value, fn}}, Constant: true})
			return nil
		case OverloadedFunction:
			value.Overloads = append(value.Overloads, fn)
			e.setLocked(name, Binding{Value: value, Constant: true})
			return nil
		default:
			return fmt.Errorf("%q is already declared in this scope", name)
		}
	}
	e.setLocked(name, Binding{Value: fn, Constant: true})
	return nil
}

// ReplaceFunction swaps the function or overload declared with body for replacement.
func (e *Environment) ReplaceFunction(name string, body *ast.BlockStatement, replacement Function) error {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	binding, exists := e.lookupLocked(name)
	if !exists {
		return fmt.Errorf("%q is not declared", name)
	}
	binding = binding.settled()
	switch value := binding.Value.(type) {
	case Function:
		if value.Body == body {
			binding.Value = replacement
			e.setLocked(name, binding)
		}
	case OverloadedFunction:
		overloads := append([]Function(nil), value.Overloads...)
		for i := range overloads {
			if overloads[i].Body == body {
				overloads[i] = replacement
			}
		}
		value.Overloads = overloads
		binding.Value = value
		e.setLocked(name, binding)
	}
	return nil
}

func (e *Environment) Assign(name string, value Value) error {
	locked := e.writeLock()
	if binding, exists := e.lookupLocked(name); exists {
		if binding.Constant {
			e.writeUnlock(locked)
			return fmt.Errorf("cannot assign to constant %q", name)
		}
		binding.Value, binding.Lazy = value, false
		e.setLocked(name, binding)
		e.writeUnlock(locked)
		return nil
	}
	outer := e.outer
	e.writeUnlock(locked)
	if outer != nil {
		return outer.Assign(name, value)
	}
	return fmt.Errorf("%q is not declared", name)
}

func (e *Environment) Get(name string) (Value, bool) {
	locked := e.readLock()
	if binding, exists := e.lookupLocked(name); exists {
		e.readUnlock(locked)
		if binding.Pending {
			return nil, false
		}
		if binding.Lazy {
			binding = binding.settled()
		}
		if binding.Imported {
			if ref, ok := binding.Value.(*ImportedVar); ok {
				return ref.current(), true
			}
		}
		return binding.Value, true
	}
	outer := e.outer
	e.readUnlock(locked)
	if outer != nil {
		return outer.Get(name)
	}
	return nil, false
}

// GetModule finds the nearest module that name binds, past any other kind of value of that name.
func (e *Environment) GetModule(name string) (*Module, bool) {
	for scope := e; scope != nil; scope = scope.outer {
		locked := scope.readLock()
		binding, exists := scope.lookupLocked(name)
		scope.readUnlock(locked)
		if binding.Lazy {
			binding = binding.settled()
		}
		if module, ok := binding.Value.(*Module); exists && ok {
			return module, true
		}
	}
	return nil, false
}

// IsImported reports whether the nearest binding of name was made by an import.
func (e *Environment) IsImported(name string) bool {
	locked := e.readLock()
	binding, exists := e.lookupLocked(name)
	outer := e.outer
	e.readUnlock(locked)
	if exists {
		return binding.Imported && !binding.Pending
	}
	return outer != nil && outer.IsImported(name)
}

// ImportSource returns the qualified name that the nearest binding of name was imported from, or "".
func (e *Environment) ImportSource(name string) string {
	for ; e != nil; e = e.outer {
		locked := e.readLock()
		binding, exists := e.lookupLocked(name)
		e.readUnlock(locked)
		if exists {
			return binding.ImportSource
		}
	}
	return ""
}

// current reads the exporting module's live binding.
func (v *ImportedVar) current() Value {
	if v.Env == nil {
		return v.Initial
	}
	value, ok := v.Env.Get(v.Name)
	if !ok {
		return v.Initial
	}
	return value
}

// Delete removes the named binding from the first scope that
// contains it. Returns true when a binding was found and removed.
// Used by `del x` to retire a binding after its destructor has
// fired.
func (e *Environment) Delete(name string) bool {
	locked := e.writeLock()
	if e.deleteLocked(name) {
		if e.typeBindings != nil {
			delete(e.typeBindings, name)
		}
		e.writeUnlock(locked)
		return true
	}
	outer := e.outer
	e.writeUnlock(locked)
	if outer != nil {
		return outer.Delete(name)
	}
	return false
}

// DefineTypeAlias binds a `type` alias in this scope; names are case-insensitive.
func (e *Environment) DefineTypeAlias(name string, target *ast.TypeRef) {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	if e.typeAliases == nil {
		e.typeAliases = map[string]*ast.TypeRef{}
	}
	e.typeAliases[strings.ToLower(name)] = target
}

// GetTypeAlias resolves a `type` alias through the enclosing scopes.
func (e *Environment) GetTypeAlias(name string) (*ast.TypeRef, bool) {
	key := strings.ToLower(name)
	for env := e; env != nil; {
		locked := env.readLock()
		target, ok := env.typeAliases[key]
		outer := env.outer
		env.readUnlock(locked)
		if ok {
			return target, true
		}
		env = outer
	}
	return nil, false
}

func (e *Environment) DefineTypeBinding(name, typeName string) {
	locked := e.writeLock()
	defer e.writeUnlock(locked)
	if e.typeBindings == nil {
		e.typeBindings = map[string]string{}
	}
	if _, exists := e.typeBindings[name]; !exists {
		e.typeBindings[name] = typeName
	}
}

func (e *Environment) GetTypeBinding(name string) (string, bool) {
	if e == nil {
		return "", false
	}
	locked := e.readLock()
	if e.typeBindings != nil {
		if t, ok := e.typeBindings[name]; ok {
			e.readUnlock(locked)
			return t, true
		}
	}
	outer := e.outer
	e.readUnlock(locked)
	if outer != nil {
		return outer.GetTypeBinding(name)
	}
	return "", false
}

// TypeBindingNames returns all type-binding names reachable through
// this environment chain. Order is unspecified; callers should not
// rely on it.
func (e *Environment) TypeBindingNames() []string {
	if e == nil {
		return nil
	}
	seen := map[string]struct{}{}
	var names []string
	for env := e; env != nil; env = env.outer {
		locked := env.readLock()
		for name := range env.typeBindings {
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			names = append(names, name)
		}
		env.readUnlock(locked)
	}
	return names
}

func (e *Environment) Names() []string {
	locked := e.readLock()
	defer e.readUnlock(locked)
	names := make([]string, 0, e.bindingCountLocked())
	for i := uint8(0); i < e.inlineCount; i++ {
		if !e.inline[i].binding.Pending {
			names = append(names, e.inline[i].name)
		}
	}
	for name, b := range e.store {
		if !b.Pending {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (e *Environment) VisibleNames() []string {
	seen := map[string]bool{}
	var names []string
	for env := e; env != nil; env = env.outer {
		locked := env.readLock()
		for i := uint8(0); i < env.inlineCount; i++ {
			name := env.inline[i].name
			if seen[name] {
				continue
			}
			seen[name] = true
			if !env.inline[i].binding.Pending {
				names = append(names, name)
			}
		}
		for name, b := range env.store {
			if seen[name] {
				continue
			}
			seen[name] = true
			if !b.Pending {
				names = append(names, name)
			}
		}
		env.readUnlock(locked)
	}
	sort.Strings(names)
	return names
}

// CapturedValues returns the values of names bound in a nested scope of this chain, skipping the module scope at its root; all takes every nested binding.
func (e *Environment) CapturedValues(names map[string]bool, all bool) []Value {
	var out []Value
	found := map[string]bool{}
	for env := e; env != nil && env.outer != nil; env = env.outer {
		env.ForEachBinding(func(name string, b Binding) {
			if found[name] || !all && !names[name] {
				return
			}
			found[name] = true
			if ref, ok := b.Value.(*ImportedVar); ok && b.Imported {
				out = append(out, ref.current())
				return
			}
			out = append(out, b.Value)
		})
	}
	return out
}
