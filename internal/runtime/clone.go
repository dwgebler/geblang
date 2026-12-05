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
	// keepFrozen makes clones carry the source's Frozen flag. Used by the
	// shared-store snapshot path, where frozenness is part of the value.
	keepFrozen bool
	// shareTypes keeps class and interface identity for value-level copies.
	shareTypes bool
	// keepInstanceFrozen keeps instance immutability while collections still copy unfrozen.
	keepInstanceFrozen bool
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

func CloneEnvironment(env *Environment) *Environment {
	state := newCloneState()
	return state.cloneEnvironment(env)
}

func CloneValue(value Value) Value {
	state := newCloneState()
	state.shareTypes = true
	state.keepInstanceFrozen = true
	return state.cloneValue(value)
}

// CloneSnapshot deep-clones value for a copy-in/copy-out container such as
// store.Store. Unlike CloneValue, frozen collections and instances stay
// frozen in the copy.
func CloneSnapshot(value Value) Value {
	state := newCloneState()
	state.keepFrozen = true
	state.shareTypes = true
	return state.cloneValue(value)
}

// CloneVMValues deep-clones a globals snapshot for per-request server-handler
// isolation. Boxed reference values are recursively copied (sharing structure
// within the snapshot via one cloneState), so a handler's mutations stay in its
// own copy and cannot reach the host or another request. Primitive kinds are
// inline and copied trivially.
func CloneVMValues(values []VMValue) []VMValue {
	state := newCloneState()
	out := make([]VMValue, len(values))
	for i, v := range values {
		if v.Kind == VMKindBoxed && v.Boxed != nil {
			out[i] = VMValue{Kind: VMKindBoxed, Boxed: state.cloneValue(v.Boxed)}
		} else {
			out[i] = v
		}
	}
	return out
}

// CloneIsolated clones a globals snapshot and a callable through ONE cloneState, so a value aliased by both a global and a closure upvalue stays a single shared object in the isolated copy.
func CloneIsolated(globals []VMValue, callable Value) ([]VMValue, Value) {
	state := newCloneState()
	out := make([]VMValue, len(globals))
	for i, v := range globals {
		if v.Kind == VMKindBoxed && v.Boxed != nil {
			out[i] = VMValue{Kind: VMKindBoxed, Boxed: state.cloneValue(v.Boxed)}
		} else {
			out[i] = v
		}
	}
	return out, state.cloneValue(callable)
}

func CloneFunction(fn Function) Function {
	state := newCloneState()
	return state.cloneFunction(fn)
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
	env.ForEachBinding(func(name string, binding Binding) {
		cloned.setLocked(name, Binding{Value: s.cloneValue(binding.Value), Constant: binding.Constant, Imported: binding.Imported, ImportSource: binding.ImportSource})
	})
	return cloned
}

func (s *cloneState) cloneValue(value Value) Value {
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
		cloned := &List{Elements: make([]Value, len(value.Elements)), ElementTypes: append([]string(nil), value.ElementTypes...)}
		CopyCollectionType(value, cloned)
		cloned.Frozen = s.keepFrozen && value.Frozen
		s.lists[value] = cloned
		for i, element := range value.Elements {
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
				return cloned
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
		if s.keepFrozen && value.Frozen {
			cloned = cloned.copyHeader()
			cloned.Frozen = true
			if id != 0 {
				s.dicts[id] = cloned
			}
		}
		return cloned
	case Set:
		var id uintptr
		if value.Elements != nil {
			id = reflect.ValueOf(value.Elements).Pointer()
		}
		if id != 0 {
			if cloned, ok := s.sets[id]; ok {
				return cloned
			}
		}
		elements := make(map[string]SetEntry, len(value.Elements))
		cloned := NewSet(elements)
		cloned.ElementTypes = append([]string(nil), value.ElementTypes...)
		cloned.Frozen = s.keepFrozen && value.Frozen
		CopyCollectionType(value, cloned)
		if id != 0 {
			s.sets[id] = cloned
		}
		for key, entry := range value.Elements {
			elements[key] = SetEntry{Value: s.cloneValue(entry.Value)}
		}
		return cloned
	case Range:
		return Range{
			Start:     new(big.Int).Set(value.Start),
			End:       new(big.Int).Set(value.End),
			Exclusive: value.Exclusive,
			Step:      new(big.Int).Set(value.Step),
		}
	case Function:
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
		cloned.Value = s.cloneValue(value.Value)
		return cloned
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
	fn.OriginalEnv = s.cloneEnvironment(fn.OriginalEnv)
	fn.OriginalReturnType = cloneTypeRef(fn.OriginalReturnType)
	fn.Env = s.cloneEnvironment(fn.Env)
	fn.TypeParameters = append([]string(nil), fn.TypeParameters...)
	fn.TypeParamConstraints = cloneTypeParamConstraints(fn.TypeParamConstraints)
	return fn
}

func (s *cloneState) cloneModule(module *Module) *Module {
	if module == nil {
		return nil
	}
	if cloned, ok := s.modules[module]; ok {
		return cloned
	}
	cloned := &Module{Name: module.Name, Canonical: module.Canonical, Exports: map[string]Value{}, Vars: module.Vars}
	s.modules[module] = cloned
	cloned.Env = s.cloneEnvironment(module.Env)
	for name, value := range module.Exports {
		cloned.Exports[name] = s.cloneValue(value)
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
		DefinitionLine:        class.DefinitionLine,
		DefinitionColumn:      class.DefinitionColumn,
		ParentArguments:       append([]string(nil), class.ParentArguments...),
		ImplementsArguments:   append([][]string(nil), class.ImplementsArguments...),
		TypeParameters:        append([]string(nil), class.TypeParameters...),
		TypeParamConstraints:  cloneTypeParamConstraints(class.TypeParamConstraints),
		Fields:                append([]Field(nil), class.Fields...),
		Decorators:            append([]ast.Decorator(nil), class.Decorators...),
		Declared:              class.Declared,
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
	}
	s.classes[class] = cloned
	if class.FieldChecks != nil {
		// Cached checks reference the original environment and must be rebuilt.
		cloned.FieldChecks = &sync.Map{}
	}
	if class.Destructor != nil {
		destructor := s.cloneFunction(*class.Destructor)
		cloned.Destructor = &destructor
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
	if iface == nil || s.shareTypes {
		return iface
	}
	if cloned, ok := s.ifaces[iface]; ok {
		return cloned
	}
	cloned := &Interface{Name: iface.Name, Doc: iface.Doc, Module: iface.Module, DefinitionPath: iface.DefinitionPath, DefinitionLine: iface.DefinitionLine, DefinitionColumn: iface.DefinitionColumn, TypeParameters: append([]string(nil), iface.TypeParameters...), Methods: append([]*ast.FunctionSignature(nil), iface.Methods...), Defaults: append([]*ast.FunctionStatement(nil), iface.Defaults...), Fields: append([]*ast.DeclarationStatement(nil), iface.Fields...)}
	s.ifaces[iface] = cloned
	cloned.Env = s.cloneEnvironment(iface.Env)
	cloned.ParentArguments = append([][]string(nil), iface.ParentArguments...)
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
	return &out
}

func (s *cloneState) cloneInstance(instance *Instance) *Instance {
	if instance == nil {
		return nil
	}
	if cloned, ok := s.instances[instance]; ok {
		return cloned
	}
	cloned := &Instance{
		Class:          s.cloneClass(instance.Class),
		Fields:         map[string]Value{},
		ExtraTypeNames: append([]string(nil), instance.ExtraTypeNames...),
	}
	if len(instance.TypeBindings) > 0 {
		cloned.TypeBindings = make(map[string]string, len(instance.TypeBindings))
		for name, bound := range instance.TypeBindings {
			cloned.TypeBindings[name] = bound
		}
	}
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
	for name, value := range instance.Fields {
		cloned.Fields[name] = s.cloneValue(value)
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
