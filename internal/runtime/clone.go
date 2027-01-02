package runtime

import (
	"math/big"
	"reflect"
	"sync"

	"geblang/internal/ast"
)

type cloneState struct {
	envs      map[*Environment]*Environment
	modules   map[*Module]*Module
	classes   map[*Class]*Class
	ifaces    map[*Interface]*Interface
	instances map[*Instance]*Instance
	lists     map[*List]*List
	dicts     map[uintptr]Dict
	sets      map[uintptr]Set
	cells     map[*BytecodeCell]*BytecodeCell
	methods   map[*FunctionIdentity]Function
	arrays    map[*NDArray]*NDArray
	buffers   map[uintptr]any
	cows      map[uintptr]*NDCow
	exprs     map[*DFExpr]*DFExpr
	// hooks, when set, collects copies that run __clone or need destructor tracking.
	hooks         *CopyHooks
	copyClasses   map[*Class]copyClassInfo
	lastCopyClass *Class
	lastCopyInfo  copyClassInfo
	copied        []copiedInstance
	// keepFrozen makes clones carry the source's Frozen flag.
	keepFrozen bool
	// shareTypes marks a value-level copy: classes, interfaces and module scopes stay shared.
	shareTypes bool
	// keepInstanceFrozen keeps instance immutability while collections still copy unfrozen.
	keepInstanceFrozen bool
	// isolate marks a per-request VM copy, where function values follow their copied receiver or closure.
	isolate bool
	// lazy, when set, defers module-scope bindings until the request first uses them.
	lazy LazyCopier
	// lazyExports, when set, defers each module export until the request first reads it.
	lazyExports LazyCopier
	depth       int
	tooDeep     bool
}

// dictIdentity returns a stable pointer key for a dict's shared backing (the data store, or the literal Entries map), so aliases clone once and self-referential dicts terminate.
func dictIdentity(d Dict) uintptr {
	if d.dictHeader == nil {
		return 0
	}
	if d.data != nil {
		return reflect.ValueOf(d.data).Pointer()
	}
	if d.Entries != nil {
		return reflect.ValueOf(d.Entries).Pointer()
	}
	return 0
}

// dictView returns a copied dict as source's view of it: frozen and writable aliases share one copy.
func (s *cloneState) dictView(source, cloned Dict) Dict {
	if !s.keepFrozen || !source.Frozen {
		return cloned
	}
	view := cloned.copyHeader()
	view.Frozen = true
	return view
}

func CloneValue(value Value) Value {
	out, _ := CloneValueChecked(value)
	return out
}

func CloneValueChecked(value Value) (Value, error) {
	state := newCloneState()
	state.shareTypes = true
	state.keepInstanceFrozen = true
	out := state.cloneValue(value)
	if state.tooDeep {
		return value, ErrValueTooDeep
	}
	return out, nil
}

// CloneSnapshot deep-clones value for a copy-in/copy-out container such as
// store.Store. Unlike CloneValue, frozen collections and instances stay
// frozen in the copy.
func CloneSnapshot(value Value) Value {
	out, _ := CloneSnapshotChecked(value)
	return out
}

func CloneSnapshotChecked(value Value) (Value, error) {
	state := newCloneState()
	state.keepFrozen = true
	state.shareTypes = true
	out := state.cloneValue(value)
	if state.tooDeep {
		return value, ErrValueTooDeep
	}
	return out, nil
}

// CloneVMValues deep-clones a globals snapshot for per-request isolation through one cloneState.
func CloneVMValues(values []VMValue) []VMValue {
	return NewIsolatedCloner().CloneVMValues(values)
}

// IsolatedCloner copies values for one isolated request; a value reached again through any later clone maps to the same copy, so aliases survive across modules' globals and upvalues.
type IsolatedCloner struct {
	state *cloneState
}

func NewIsolatedCloner() *IsolatedCloner {
	state := newCloneState()
	state.isolate = true
	state.keepFrozen = true
	return &IsolatedCloner{state: state}
}

// DeferExports makes copied modules copy each export through via on first read.
func (c *IsolatedCloner) DeferExports(via LazyCopier) { c.state.lazyExports = via }

// CloneVMValues returns a copy of values; boxed references are deep-copied, inline kinds copied as is.
func (c *IsolatedCloner) CloneVMValues(values []VMValue) []VMValue {
	defer lockRequestCopy()()
	out := make([]VMValue, len(values))
	for i, v := range values {
		v = unsharedVar(v)
		if v.Kind == VMKindBoxed && v.Boxed != nil {
			out[i] = VMValue{Kind: VMKindBoxed, Boxed: c.state.cloneValue(v.Boxed)}
		} else {
			out[i] = v
		}
	}
	return out
}

// DeferVMValues returns a copy of values whose boxed references are copied through via on first use.
func DeferVMValues(values []VMValue, via LazyCopier) []VMValue {
	out := make([]VMValue, len(values))
	deferred := 0
	for i, v := range values {
		v = unsharedVar(v)
		out[i] = v
		if v.Kind == VMKindBoxed && !CopiesAsIs(v.Boxed) {
			deferred++
		}
	}
	if deferred == 0 {
		return out
	}
	pool := make([]LazyCopy, deferred)
	for i, v := range out {
		if v.Kind == VMKindBoxed && !CopiesAsIs(v.Boxed) {
			deferred--
			pool[deferred].Init(v.Boxed, via)
			out[i].Boxed = &pool[deferred]
		}
	}
	return out
}

// unsharedVar keeps a request from ever holding a variable of the program.
func unsharedVar(v VMValue) VMValue {
	if shared, ok := v.Boxed.(*SharedVar); ok && v.Kind == VMKindBoxed {
		return shared.Load()
	}
	return v
}

func (c *IsolatedCloner) CloneValue(value Value) Value {
	defer lockRequestCopy()()
	return c.state.cloneValue(value)
}

func CloneFunction(fn Function) Function {
	state := newCloneState()
	state.keepFrozen = true
	return state.cloneFunction(fn)
}

// RequestCloner copies program state into one isolated evaluator request on demand; every copy goes through one memo, so a value reached twice maps to the same copy.
type RequestCloner struct {
	mu    sync.Mutex
	state *cloneState
}

func NewRequestCloner() *RequestCloner {
	c := &RequestCloner{state: newCloneState()}
	c.state.keepFrozen = true
	c.state.lazy, c.state.lazyExports = c, c
	return c
}

func (c *RequestCloner) CopyLazy(value Value) Value {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer lockRequestCopy()()
	return c.state.cloneValue(value)
}

func (c *RequestCloner) CloneFunction(fn Function) Function {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer lockRequestCopy()()
	return c.state.cloneFunction(fn)
}

func (c *RequestCloner) CloneValue(value Value) Value {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer lockRequestCopy()()
	return c.state.cloneValue(value)
}

func (c *RequestCloner) CloneModule(module *Module) *Module {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer lockRequestCopy()()
	return c.state.cloneModule(module)
}

// RootEnvironment is the outermost scope of env's chain: the module scope a function was declared in.
func RootEnvironment(env *Environment) *Environment {
	for env != nil && env.outer != nil {
		env = env.outer
	}
	return env
}

func newCloneState() *cloneState {
	return &cloneState{
		envs:      map[*Environment]*Environment{},
		modules:   map[*Module]*Module{},
		classes:   map[*Class]*Class{},
		ifaces:    map[*Interface]*Interface{},
		instances: map[*Instance]*Instance{},
		lists:     map[*List]*List{},
		dicts:     map[uintptr]Dict{},
		sets:      map[uintptr]Set{},
		cells:     map[*BytecodeCell]*BytecodeCell{},
	}
}

func (s *cloneState) cloneEnvironment(env *Environment) *Environment {
	if env == nil {
		return nil
	}
	if cloned, ok := s.envs[env]; ok {
		return cloned
	}
	// A root environment is a module scope; its globals are not part of a function value.
	if s.shareTypes && env.outer == nil {
		return env
	}
	cloned := &Environment{}
	s.envs[env] = cloned
	cloned.outer = s.cloneEnvironment(env.outer)
	env.mu.RLock()
	if len(env.typeAliases) > 0 {
		cloned.typeAliases = make(map[string]*ast.TypeRef, len(env.typeAliases))
		for name, target := range env.typeAliases {
			cloned.typeAliases[name] = target
		}
	}
	env.mu.RUnlock()
	// The memo above breaks recursion before any re-entry into this
	// environment, so visiting under the read lock cannot self-deadlock.
	deferred := s.lazy != nil && env.outer == nil
	env.ForEachBinding(func(name string, binding Binding) {
		out := Binding{Constant: binding.Constant, Imported: binding.Imported, ImportSource: binding.ImportSource, Type: binding.Type}
		if deferred && !CopiesAsIs(binding.Value) {
			out.Value, out.Lazy = NewLazyCopy(binding.Value, s.lazy), true
		} else {
			out.Value = s.cloneValue(binding.Value)
		}
		cloned.setLocked(name, out)
	})
	return cloned
}

// cloneValue stops copying past MaxValueDepth; the checked entry points report it.
func (s *cloneState) cloneValue(value Value) Value {
	if s.depth >= MaxValueDepth {
		s.tooDeep = true
		return value
	}
	s.depth++
	out := s.cloneValueAt(value)
	s.depth--
	return out
}

func (s *cloneState) cloneValueAt(value Value) Value {
	switch value := value.(type) {
	case nil:
		return nil
	case Null:
		return value
	case Bool:
		return value
	case Int:
		return Int{Value: new(big.Int).Set(value.Value)}
	case Decimal:
		return Decimal{Value: new(big.Rat).Set(value.Value)}
	case Float:
		return value
	case String:
		return value
	case Bytes:
		return Bytes{Value: append([]byte(nil), value.Value...)}
	case *List:
		if cloned, ok := s.lists[value]; ok {
			return cloned
		}
		items := value.Items()
		cloned := &List{Elements: make([]Value, len(items)), ElementTypes: append([]string(nil), value.ElementTypes...)}
		CopyCollectionType(value, cloned)
		cloned.Frozen = s.keepFrozen && value.Frozen
		s.lists[value] = cloned
		for i, element := range items {
			cloned.Elements[i] = s.cloneValue(element)
		}
		return cloned
	case Dict:
		if value.dictHeader == nil {
			return NewDict()
		}
		id := dictIdentity(value)
		if id != 0 {
			if cloned, ok := s.dicts[id]; ok {
				return s.dictView(value, cloned)
			}
		}
		cloned := NewDictHint(value.Len())
		CopyCollectionType(value, cloned)
		cloned.ElementTypes = append([]string(nil), value.ElementTypes...)
		if id != 0 {
			s.dicts[id] = cloned
		}
		value.ForEachEntry(func(key string, entry DictEntry) bool {
			cloned.PutEntry(key, DictEntry{Key: s.cloneValue(entry.Key), Value: s.cloneValue(entry.Value)})
			return true
		})
		return s.dictView(value, cloned)
	case Set:
		var id uintptr
		if value.Elements != nil {
			id = reflect.ValueOf(value.Elements).Pointer()
		}
		if id != 0 {
			if cloned, ok := s.sets[id]; ok {
				cloned.Frozen = s.keepFrozen && value.Frozen
				return cloned
			}
		}
		elements := make(map[string]SetEntry, value.Len())
		cloned := NewSet(elements)
		cloned.ElementTypes = append([]string(nil), value.ElementTypes...)
		CopyCollectionType(value, cloned)
		if id != 0 {
			s.sets[id] = cloned
		}
		for key, entry := range value.All() {
			elements[key] = SetEntry{Value: s.cloneValue(entry.Value)}
		}
		cloned.Frozen = s.keepFrozen && value.Frozen
		return cloned
	case Range:
		return Range{
			Start:     new(big.Int).Set(value.Start),
			End:       new(big.Int).Set(value.End),
			Exclusive: value.Exclusive,
			Step:      new(big.Int).Set(value.Step),
		}
	case Function:
		if s.isolate && value.Rebinding != nil && value.Rebinding.Bridged {
			// The request VM calls the copied closure itself, so it runs against the request's globals.
			return s.cloneValue(value.Rebinding.Receiver)
		}
		return s.cloneFunction(value)
	case OverloadedFunction:
		overloads := make([]Function, len(value.Overloads))
		for i, overload := range value.Overloads {
			overloads[i] = s.cloneFunction(overload)
		}
		callables := make([]Value, len(value.Callables))
		for i, callable := range value.Callables {
			callables[i] = s.cloneValue(callable)
		}
		signatures := make([]Value, len(value.Signatures))
		for i, signature := range value.Signatures {
			signatures[i] = s.cloneValue(signature)
		}
		return OverloadedFunction{Signatures: signatures, Name: value.Name, Overloads: overloads, Module: value.Module, Indices: append([]int64(nil), value.Indices...), Callables: callables, Defaults: value.Defaults, TypeArguments: value.TypeArguments}
	case *Module:
		return s.cloneModule(value)
	case BytecodeFunction:
		return value
	case BytecodeClosure:
		upvalues := make([]Value, len(value.Upvalues))
		for i, upvalue := range value.Upvalues {
			upvalues[i] = s.cloneValue(upvalue)
		}
		value.Upvalues = upvalues
		return value
	case BytecodeClass:
		return value
	case BoundClass:
		return BoundClass{Class: s.cloneValue(value.Class), TypeArgs: value.TypeArgs}
	case *BytecodeCell:
		if value == nil {
			return value
		}
		if cloned, ok := s.cells[value]; ok {
			return cloned
		}
		cloned := &BytecodeCell{}
		s.cells[value] = cloned
		cloned.Value = s.cloneValue(value.Load())
		return cloned
	case EnumVariant:
		if len(value.Fields) == 0 {
			return value
		}
		fields := make([]Value, len(value.Fields))
		for i, field := range value.Fields {
			fields[i] = s.cloneValue(field)
		}
		value.Fields = fields
		return value
	case *NDArray:
		if !s.shareTypes {
			return s.isolateNDArray(value)
		}
		return s.cloneNDArray(value)
	case *DFExpr:
		if !s.shareTypes {
			return value
		}
		return s.cloneDFExpr(value)
	case NativeObject:
		return value
	case Error:
		return value
	case Type:
		return value
	case *Class:
		return s.cloneClass(value)
	case *Interface:
		return s.cloneInterface(value)
	case *Instance:
		return s.cloneInstance(value)
	case DecoratorTarget:
		if value.Callable != nil {
			value.Callable = s.cloneValue(value.Callable)
		}
		return value
	case *Task, *Generator:
		ShareUncopied(value)
		return value
	case *ImportedVar:
		ref := *value
		ref.Env = s.cloneEnvironment(value.Env)
		ref.Initial = s.cloneValue(value.Initial)
		return &ref
	default:
		return value
	}
}

func (s *cloneState) cloneFunction(fn Function) Function {
	if (s.shareTypes || s.isolate) && fn.Rebinding != nil {
		if rebound, ok := s.rebindMethod(fn); ok {
			return rebound
		}
	}
	if fn.Bound != nil && fn.Bound.Rebuild != nil {
		overloads := make([]Function, len(fn.Bound.Overloads))
		for i, overload := range fn.Bound.Overloads {
			overloads[i] = s.cloneFunction(overload)
		}
		copied := fn.Bound.Rebuild(overloads, s.cloneInstance(fn.Bound.Instance))
		fn.Bound, fn.Native = copied.Bound, copied.Native
	}
	fn.OriginalEnv = s.cloneEnvironment(fn.OriginalEnv)
	fn.OriginalReturnType = cloneTypeRef(fn.OriginalReturnType)
	fn.Env = s.cloneEnvironment(fn.Env)
	// parent() resolves through the owner class, which must be the copy whose constructors run in the cloned scope.
	fn.OwnerClass = s.cloneClass(fn.OwnerClass)
	fn.LexicalClass = s.cloneClass(fn.LexicalClass)
	fn.TypeParameters = append([]string(nil), fn.TypeParameters...)
	fn.TypeParamConstraints = cloneTypeParamConstraints(fn.TypeParamConstraints)
	return fn
}

// rebindMethod binds a copied method value to the copy of its receiver, once per original value.
func (s *cloneState) rebindMethod(fn Function) (Function, bool) {
	if fn.Identity != nil {
		if rebound, ok := s.methods[fn.Identity]; ok {
			return rebound, true
		}
	}
	rebound, ok := fn.Rebinding.Rebind(s.cloneValue(fn.Rebinding.Receiver))
	if !ok {
		return Function{}, false
	}
	if fn.Identity != nil {
		if s.methods == nil {
			s.methods = map[*FunctionIdentity]Function{}
		}
		s.methods[fn.Identity] = rebound
	}
	return rebound, true
}

func (s *cloneState) cloneModule(module *Module) *Module {
	if module == nil || module.shared {
		return module
	}
	if cloned, ok := s.modules[module]; ok {
		return cloned
	}
	cloned := &Module{Name: module.Name, Canonical: module.Canonical, TypeAliases: module.TypeAliases, Vars: module.Vars}
	s.modules[module] = cloned
	cloned.Env = s.cloneEnvironment(module.Env)
	if s.lazyExports != nil {
		cloned.request = &requestExports{source: module, via: s.lazyExports}
		return cloned
	}
	names := module.ExportNames()
	cloned.Exports = make(map[string]Value, len(names))
	for _, name := range names {
		cloned.Exports[name] = s.cloneValue(module.heldExport(name))
	}
	return cloned
}

func (s *cloneState) cloneClass(class *Class) *Class {
	if class == nil || s.shareTypes {
		return class
	}
	if cloned, ok := s.classes[class]; ok {
		return cloned
	}
	cloned := &Class{
		Name:                  class.Name,
		Doc:                   class.Doc,
		Module:                class.Module,
		DefinitionModule:      class.DefinitionModule,
		DefinitionPath:        class.DefinitionPath,
		DefinitionLine:        class.DefinitionLine,
		DefinitionColumn:      class.DefinitionColumn,
		ParentArguments:       append([]string(nil), class.ParentArguments...),
		ParentType:            class.ParentType,
		ImplementsArguments:   append([][]string(nil), class.ImplementsArguments...),
		TypeParameters:        append([]string(nil), class.TypeParameters...),
		TypeParamConstraints:  cloneTypeParamConstraints(class.TypeParamConstraints),
		Fields:                append([]Field(nil), class.Fields...),
		SkippedFields:         class.SkippedFields,
		SetOnceFields:         class.SetOnceFields,
		Decorators:            append([]ast.Decorator(nil), class.Decorators...),
		Declared:              class.Declared,
		OpensCursors:          class.OpensCursors,
		Immutable:             class.Immutable,
		ImmutableFields:       append([]string(nil), class.ImmutableFields...),
		StaticTypes:           cloneTypeParamConstraints(class.StaticTypes),
		StaticFieldDecorators: map[string][]ast.Decorator{},
		Methods:               map[string][]Function{},
		StaticMethods:         map[string][]Function{},
		MethodMetadata:        map[string][]FunctionMetadata{},
		StaticMetadata:        map[string][]FunctionMetadata{},
		StaticValues:          map[string]Value{},
		Constructors:          make([]Function, len(class.Constructors)),
		TypeNamed:             class.TypeNamed,
	}
	s.classes[class] = cloned
	if class.FieldChecks != nil {
		// Cached checks reference the original environment and must be rebuilt.
		cloned.FieldChecks = &sync.Map{}
	}
	if class.Destructor != nil {
		destructor := s.cloneFunction(*class.Destructor)
		cloned.Destructor, cloned.DestructorCallsParent = &destructor, class.DestructorCallsParent
	}
	for name, decorators := range class.StaticFieldDecorators {
		cloned.StaticFieldDecorators[name] = append([]ast.Decorator(nil), decorators...)
	}
	cloned.Parent = s.cloneClass(class.Parent)
	cloned.Implements = make([]*Interface, len(class.Implements))
	for i, iface := range class.Implements {
		cloned.Implements[i] = s.cloneInterface(iface)
	}
	for name, methods := range class.Methods {
		cloned.Methods[name] = cloneFunctions(s, methods)
	}
	for name, methods := range class.StaticMethods {
		cloned.StaticMethods[name] = cloneFunctions(s, methods)
	}
	for name, metadata := range class.MethodMetadata {
		cloned.MethodMetadata[name] = append([]FunctionMetadata(nil), metadata...)
	}
	for name, metadata := range class.StaticMetadata {
		cloned.StaticMetadata[name] = append([]FunctionMetadata(nil), metadata...)
	}
	for name, value := range class.StaticValuesSnapshot() {
		cloned.StaticValues[name] = s.cloneValue(value)
	}
	for i, constructor := range class.Constructors {
		cloned.Constructors[i] = s.cloneFunction(constructor)
	}
	cloned.Env = s.cloneEnvironment(class.Env)
	return cloned
}

func (s *cloneState) cloneInterface(iface *Interface) *Interface {
	if iface == nil || s.shareTypes || (s.isolate || s.lazyExports != nil) && !iface.hasScope() {
		return iface
	}
	if cloned, ok := s.ifaces[iface]; ok {
		return cloned
	}
	cloned := &Interface{Name: iface.Name, Doc: iface.Doc, Module: iface.Module, DefinitionPath: iface.DefinitionPath, DefinitionLine: iface.DefinitionLine, DefinitionColumn: iface.DefinitionColumn, TypeParameters: append([]string(nil), iface.TypeParameters...), Methods: append([]*ast.FunctionSignature(nil), iface.Methods...), Defaults: append([]*ast.FunctionStatement(nil), iface.Defaults...), Fields: append([]*ast.DeclarationStatement(nil), iface.Fields...)}
	s.ifaces[iface] = cloned
	cloned.Env = s.cloneEnvironment(iface.Env)
	cloned.ParentArguments = append([][]string(nil), iface.ParentArguments...)
	cloned.ParentArgumentsShown = append([][]string(nil), iface.ParentArgumentsShown...)
	cloned.Parents = make([]*Interface, len(iface.Parents))
	for i, parent := range iface.Parents {
		cloned.Parents[i] = s.cloneInterface(parent)
	}
	return cloned
}

func cloneTypeParamConstraints(in map[string]*ast.TypeRef) map[string]*ast.TypeRef {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]*ast.TypeRef, len(in))
	for name, ref := range in {
		out[name] = cloneTypeRef(ref)
	}
	return out
}

func cloneTypeRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if len(ref.Arguments) > 0 {
		out.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
		for i, arg := range ref.Arguments {
			out.Arguments[i] = cloneTypeRef(arg)
		}
	}
	out.Left = cloneTypeRef(ref.Left)
	out.Right = cloneTypeRef(ref.Right)
	return out.WithSignatureMapped(cloneTypeRef)
}

func (s *cloneState) cloneInstance(instance *Instance) *Instance {
	if instance == nil {
		return nil
	}
	if cloned, ok := s.instances[instance]; ok {
		return cloned
	}
	var cloned *Instance
	if shape := instance.shape; shape != nil {
		cloned = NewShapedInstance(s.cloneClass(instance.Class), shape)
	} else {
		cloned = NewInstance(s.cloneClass(instance.Class), nil)
	}
	cloned.ExtraTypeNames = append([]string(nil), instance.ExtraTypeNames...)
	if len(instance.TypeBindings) > 0 {
		cloned.TypeBindings = make(map[string]string, len(instance.TypeBindings))
		for name, bound := range instance.TypeBindings {
			cloned.TypeBindings[name] = bound
		}
	}
	cloned.scopes = instance.scopes
	if s.keepFrozen || s.keepInstanceFrozen {
		cloned.Frozen = instance.Frozen
		if len(instance.LockedFields) > 0 {
			cloned.LockedFields = make(map[string]bool, len(instance.LockedFields))
			for name, locked := range instance.LockedFields {
				cloned.LockedFields[name] = locked
			}
		}
	}
	s.instances[instance] = cloned
	if s.hooks != nil {
		s.noteCopy(instance, cloned)
	}
	if instance.Err != nil {
		state := *instance.Err
		if state.Object != nil {
			state.Object = s.cloneInstance(state.Object)
		}
		if state.Fields != nil {
			state.Fields = make(map[string]Value, len(instance.Err.Fields))
			for name, value := range instance.Err.Fields {
				state.Fields[name] = s.cloneValue(value)
			}
		}
		cloned.Err = &state
	}
	for name, value := range instance.Fields() {
		cloned.SetField(name, s.cloneValue(value))
	}
	return cloned
}

func cloneFunctions(s *cloneState, functions []Function) []Function {
	out := make([]Function, len(functions))
	for i, fn := range functions {
		out[i] = s.cloneFunction(fn)
	}
	return out
}
