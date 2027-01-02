package bytecode

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

// adoptedDefaultMethodNames lists the interface defaults a class or enum of this module adopts itself, which reflect.methods counts as its own.
func (vm *VM) adoptedDefaultMethodNames(value runtime.Value) []string {
	switch v := value.(type) {
	case runtime.DecoratorTarget:
		if v.Class != nil && vm.ownsModule(v.Class.Module) {
			return vm.classDefaultMethodNames(v.Class.Name)
		}
	case runtime.BytecodeClass:
		if v.Module == vm.moduleName {
			return vm.classDefaultMethodNames(v.Name)
		}
		return vm.foreignClassDefaultNames(vm.canonicalClassValue(v))
	case *runtime.Instance:
		return vm.runtimeClassDefaultNames(v.Class)
	case *runtime.EnumDef:
		var names []string
		for _, candidate := range vm.enumRemoteDefaults(v) {
			names = append(names, vm.defaultMethodName(candidate.def, candidate.method))
		}
		return names
	}
	return nil
}

func (vm *VM) classDefaultMethodNames(className string) []string {
	idx, ok := vm.curMod.classIndex[strings.ToLower(className)]
	if !ok || vm.curMod.Chunk.Classes[idx].Name != className {
		return nil
	}
	var names []string
	for key, indices := range vm.curMod.Chunk.Classes[idx].Methods {
		for _, index := range indices {
			if index >= 0 && int(index) < len(vm.curMod.Chunk.Functions) && vm.curMod.Chunk.Functions[index].DefaultOwner != "" {
				names = append(names, bytecodeFunctionMetadataName(key, []runtime.FunctionMetadata{{Name: vm.curMod.Chunk.Functions[index].Name}}))
				break
			}
		}
	}
	for method, def := range vm.interfaceFallbacks[int64(idx)] {
		names = append(names, vm.defaultMethodName(def, method))
	}
	return names
}

func (vm *VM) runtimeClassDefaultNames(class *runtime.Class) []string {
	if class == nil {
		return nil
	}
	if class.Module == vm.moduleName {
		return vm.classDefaultMethodNames(class.Name)
	}
	if vm.moduleLoader != nil {
		if resolved, ok := vm.moduleLoader.ClassValueInModule(class.Module, class.Name); ok {
			if value, ok := resolved.(runtime.BytecodeClass); ok {
				return vm.foreignClassDefaultNames(value)
			}
		}
	}
	return nil
}

// foreignClassDefaultNames resolves another module's class defaults through its interfaces, since only its home VM records the cross-module ones.
func (vm *VM) foreignClassDefaultNames(class runtime.BytecodeClass) []string {
	if vm.moduleLoader == nil || class.Module == vm.moduleName {
		return nil
	}
	var names []string
	for _, ref := range class.Interfaces {
		module, name := class.Module, ref
		if m, n, ok := splitQualifiedClassName(ref); ok {
			module, name = m, n
		}
		info, ok := vm.remoteInterface(module, name)
		if !ok {
			continue
		}
		for _, candidate := range vm.remoteInterfaceDefaults(module, info, map[string]bool{}) {
			names = append(names, vm.defaultMethodName(candidate.def, candidate.method))
		}
	}
	return names
}

// reflectedErrorClass is the error whose class a call's error argument reflects as.
func reflectedErrorClass(fn string, args []runtime.Value) (runtime.Error, bool) {
	if len(args) == 0 {
		return runtime.Error{}, false
	}
	if fn == "class" {
		if _, bound := reflectBoundLookup(args); bound {
			return runtime.Error{}, false
		}
	}
	return runtime.ReflectedErrorClass(fn, args[0])
}

// errorValueClass is the class an error value was constructed from.
func (vm *VM) errorValueClass(value runtime.Error) (runtime.Value, bool) {
	if value.Type == nil {
		if class, ok := runtime.BuiltinErrorClass(value.Class); ok {
			return class, true
		}
		return nil, false
	}
	module := value.Type.DeclaringModule()
	if module == vm.moduleName {
		if classIndex, ok := vm.classIndex[strings.ToLower(value.Class)]; ok && vm.chunk.Classes[classIndex].Name == value.Class {
			return vm.bytecodeClassFromInfo(vm.chunk.Classes[classIndex], int64(classIndex)), true
		}
	}
	if vm.moduleLoader != nil {
		return vm.moduleLoader.ClassValueInModule(module, value.Class)
	}
	return nil, false
}

// defaultMethodName recovers the declared spelling of a cross-module default stored under its lowered name.
func (vm *VM) defaultMethodName(def crossModuleDefault, lower string) string {
	if vm.moduleLoader == nil {
		return lower
	}
	info, err := vm.moduleLoader.ModuleFunctionInfo(def.module, def.index)
	if err != nil {
		return lower
	}
	return bytecodeFunctionMetadataName(lower, []runtime.FunctionMetadata{{Name: info.Name}})
}

func (vm *VM) reflectNativeCall(fn string, args []runtime.Value) (runtime.Value, error) {
	args = runtime.UnwrapClassArgs(args)
	if errValue, ok := reflectedErrorClass(fn, args); ok {
		if class, ok := vm.errorValueClass(errValue); ok {
			args = append([]runtime.Value{class}, args[1:]...)
		}
	}
	if len(args) > 0 && runtime.ReflectsInstanceAsClass(fn) {
		if instance, ok := args[0].(*runtime.Instance); ok && instance != nil && instance.Class != nil {
			if class, err := vm.reflectLookupNativeCall("class", args[:1]); err == nil && class != nil {
				if _, isNull := class.(runtime.Null); !isNull {
					args = append([]runtime.Value{class}, args[1:]...)
				}
			}
		}
	}
	switch fn {
	case "function", "class", "interface":
		return vm.reflectLookupNativeCall(fn, args)
	case "module":
		return vm.reflectModuleCall(args)
	case "classes":
		if len(args) != 0 {
			return nil, fmt.Errorf("reflect.classes takes no arguments")
		}
		var out []runtime.Value
		if vm.moduleLoader != nil {
			out = vm.moduleLoader.ListAllClasses()
		}
		out = append(out, vm.collectChunkClasses(vm.chunk)...)
		return &runtime.List{Elements: dedupeClassValues(out)}, nil
	case "exports":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.exports expects module")
		}
		module, ok := args[0].(*runtime.Module)
		if !ok {
			return nil, fmt.Errorf("reflect.exports expects module, got %s", args[0].TypeName())
		}
		names := module.ExportNames()
		sort.Strings(names)
		values := make([]runtime.Value, 0, len(names))
		for _, name := range names {
			values = append(values, runtime.String{Value: name})
		}
		return &runtime.List{Elements: values}, nil
	case "method", "staticMethod":
		result, err := vm.reflectMethodNativeCall(fn, args)
		if err != nil || fn != "method" {
			return result, err
		}
		return vm.withUnboundMethodCallable(result, args), nil
	case "decorators":
		if len(args) != 1 && len(args) != 2 {
			return nil, fmt.Errorf("reflect.decorators expects value and optional decorator name")
		}
		target, ok := vm.reflectDecoratorTargetValue(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.decorators expects function or class, got %s", args[0].TypeName())
		}
		filter := ""
		if len(args) == 2 {
			name, ok := args[1].(runtime.String)
			if !ok {
				return nil, fmt.Errorf("reflect.decorators decorator name must be string")
			}
			filter = name.Value
		}
		values := make([]runtime.Value, 0, len(target.Decorators))
		for _, decorator := range target.Decorators {
			if filter != "" && decorator.Name != filter {
				continue
			}
			resolved, err := vm.resolveDecorator(decorator, target.Module)
			if err != nil {
				return nil, err
			}
			values = append(values, decoratorMetadataDict(resolved))
		}
		return &runtime.List{Elements: values}, nil
	case "hasDecorator":
		if len(args) != 2 {
			return nil, fmt.Errorf("reflect.hasDecorator expects value and decorator name")
		}
		target, ok := vm.reflectDecoratorTargetValue(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.hasDecorator expects function or class, got %s", args[0].TypeName())
		}
		name, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("reflect.hasDecorator decorator name must be string")
		}
		for _, decorator := range target.Decorators {
			if decorator.Name == name.Value {
				return runtime.Bool{Value: true}, nil
			}
		}
		return runtime.Bool{Value: false}, nil
	case "decorator":
		if len(args) != 2 {
			return nil, fmt.Errorf("reflect.decorator expects value and decorator name")
		}
		target, ok := vm.reflectDecoratorTargetValue(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.decorator expects function or class, got %s", args[0].TypeName())
		}
		name, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("reflect.decorator decorator name must be string")
		}
		for _, decorator := range target.Decorators {
			if decorator.Name == name.Value {
				resolved, err := vm.resolveDecorator(decorator, target.Module)
				if err != nil {
					return nil, err
				}
				return decoratorMetadataDict(resolved), nil
			}
		}
		return runtime.Null{}, nil
	case "parameters":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.parameters expects value")
		}
		metadata, ok := vm.reflectFunctionMetadataValue(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.parameters expects function or method, got %s", args[0].TypeName())
		}
		values := make([]runtime.Value, 0, len(metadata.Parameters))
		for _, parameter := range metadata.Parameters {
			parameter, err := vm.resolveParameterDecorators(parameter, metadata.Module)
			if err != nil {
				return nil, err
			}
			entry := parameterMetadataDict(parameter)
			vm.putTypeClasses(entry.Entries, parameter.Type, metadata.Module)
			values = append(values, entry)
		}
		return &runtime.List{Elements: values}, nil
	case "isBuiltin":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.isBuiltin expects class")
		}
		return reflectIsBuiltinValue(args[0])
	case "parentClass":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.parentClass expects class")
		}
		if builtin, ok := args[0].(*runtime.Class); ok && runtime.IsBuiltinErrorClassValue(builtin) {
			if builtin.Parent == nil {
				return runtime.Null{}, nil
			}
			return builtin.Parent, nil
		}
		class, ok := vm.concreteClassValue(args[0])
		if !ok || class.Parent == "" {
			return runtime.Null{}, nil
		}
		parent := vm.resolveScopedClass(class.Parent, class.Module)
		if _, missing := parent.(runtime.Null); missing {
			if builtin, ok := runtime.BuiltinErrorClass(class.Parent); ok {
				return builtin, nil
			}
		}
		return parent, nil
	case "returnClass":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.returnClass expects value")
		}
		metadata, ok := vm.reflectFunctionMetadataValue(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.returnClass expects function or method, got %s", args[0].TypeName())
		}
		entries := map[string]runtime.DictEntry{}
		vm.putTypeClasses(entries, metadata.ReturnType, metadata.Module)
		return runtime.DictFromEntries(entries, nil), nil
	case "resolveClass", "resolveEnum":
		if len(args) != 2 {
			return nil, fmt.Errorf("reflect.%s expects scope and type name", fn)
		}
		name, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("reflect.%s type name must be string, got %s", fn, args[1].TypeName())
		}
		var module string
		if class, isClass := args[0].(runtime.BytecodeClass); isClass {
			module = class.Module
		} else if _, isBuiltin := args[0].(*runtime.Class); isBuiltin {
			return runtime.Null{}, nil
		} else if native, isNative := args[0].(runtime.Function); isNative && native.Metadata == nil {
			return runtime.Null{}, nil
		} else if metadata, isFn := vm.reflectFunctionMetadataValue(args[0]); isFn {
			module = metadata.Module
		} else {
			return nil, fmt.Errorf("reflect.%s expects function, method, class or instance, got %s", fn, args[0].TypeName())
		}
		if !runtime.IsPlainClassName(name.Value) {
			return runtime.Null{}, nil
		}
		written := vm.writtenTypeName(name.Value, module)
		if fn == "resolveEnum" {
			return vm.resolveScopedEnum(written, module), nil
		}
		resolved := vm.resolveScopedClass(written, module)
		if class, ok := resolved.(runtime.BytecodeClass); ok && !vm.classDeclarationRan(class) {
			return runtime.Null{}, nil
		}
		return resolved, nil
	case "enumCases", "enumBacking":
		enum, err := native.ReflectEnumTarget(fn, args)
		if err != nil {
			return nil, err
		}
		if fn == "enumCases" {
			return native.ReflectEnumCases(enum), nil
		}
		return native.ReflectEnumBacking(enum), nil
	case "typeParameters":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.typeParameters expects class or interface")
		}
		switch v := args[0].(type) {
		case *runtime.Class:
			return bytecodeStringList(v.TypeParameters), nil
		case *runtime.Interface:
			if info, ok := vm.reflectInterfaceInfo(v); ok {
				return bytecodeStringList(info.TypeParameters), nil
			}
			return bytecodeStringList(v.TypeParameters), nil
		}
		if info, ok := vm.reflectClassInfo(args[0]); ok {
			return bytecodeStringList(info.TypeParameters), nil
		}
		return nil, fmt.Errorf("reflect.typeParameters expects class or interface, got %s", args[0].TypeName())
	case "parentType":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.parentType expects class")
		}
		if class, ok := args[0].(*runtime.Class); ok {
			if text, ok := class.ParentTypeText(); ok {
				return runtime.String{Value: text}, nil
			}
			return runtime.Null{}, nil
		}
		info, ok := vm.reflectClassInfo(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.parentType expects class, got %s", args[0].TypeName())
		}
		if info.ParentType == "" {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: info.ParentType}, nil
	case "returnType":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.returnType expects value")
		}
		metadata, ok := vm.reflectFunctionMetadataValue(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.returnType expects function or method, got %s", args[0].TypeName())
		}
		return runtime.String{Value: metadata.ReturnType}, nil
	case "doc", "docs":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.%s expects value", fn)
		}
		doc, ok := vm.reflectDoc(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.%s expects function, method, class, or interface, got %s", fn, args[0].TypeName())
		}
		if doc == "" {
			return runtime.Null{}, nil
		}
		if fn == "docs" {
			return bytecodeDocMetadataDict(doc), nil
		}
		return runtime.String{Value: doc}, nil
	case "reaches":
		if len(args) != 2 {
			return nil, fmt.Errorf("reflect.reaches expects (root, target)")
		}
		return runtime.Bool{Value: runtime.Reaches(args[0], args[1], nil)}, nil
	case "typeOf":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.typeOf expects value")
		}
		return runtime.Type{Name: args[0].TypeName()}, nil
	case "functionName":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.functionName expects value")
		}
		metadata, ok := vm.reflectFunctionMetadataValue(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.functionName expects function or method, got %s", args[0].TypeName())
		}
		return runtime.DeclaredFunctionName(metadata.Name), nil
	case "location":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.location expects value")
		}
		return vm.reflectLocation(args[0])
	case "getField":
		if len(args) != 2 {
			return nil, fmt.Errorf("reflect.getField expects (instance, fieldName)")
		}
		instance, ok := args[0].(*runtime.Instance)
		if !ok {
			return nil, fmt.Errorf("reflect.getField expects instance, got %s", args[0].TypeName())
		}
		name, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("reflect.getField field name must be string")
		}
		if v, hit := instance.GetField(name.Value); hit {
			return v, nil
		}
		return runtime.Null{}, nil
	case "setField":
		if len(args) != 3 {
			return nil, fmt.Errorf("reflect.setField expects (instance, fieldName, value)")
		}
		instance, ok := args[0].(*runtime.Instance)
		if !ok {
			return nil, fmt.Errorf("reflect.setField expects instance, got %s", args[0].TypeName())
		}
		name, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("reflect.setField field name must be string")
		}
		if msg, ok := vm.checkFieldWrite(instance, name.Value, &args[2]); !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: msg}
		}
		locked := vm.lockProgramWrite()
		instance.SetField(name.Value, args[2])
		runtime.UnlockProgramWrite(locked)
		return instance, nil
	case "fields", "methods", "staticMethods", "parent", "interfaces", "className":
		if fn == "fields" {
			inherited := false
			if len(args) == 2 {
				flag, ok := args[1].(runtime.Bool)
				if !ok {
					return nil, fmt.Errorf("reflect.fields inherited must be bool")
				}
				inherited = flag.Value
			}
			if len(args) == 1 || len(args) == 2 {
				return vm.cachedReflectFields(args[0], inherited)
			}
		}
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.%s expects class", fn)
		}
		if variant, isVariant := args[0].(runtime.EnumVariant); isVariant && variant.Enum != nil && fn == "methods" {
			args = []runtime.Value{variant.Enum}
		}
		if iface, isIface := args[0].(*runtime.Interface); isIface && iface != nil && fn == "className" {
			return runtime.String{Value: stripModulePrefix(iface.Name)}, nil
		}
		metadata, ok := vm.reflectClassMetadata(args[0])
		if !ok {
			// Fall back to built-in primitive metadata so
			// `reflect.methods([1,2,3])` and the rest of the
			// reflect API work on lists / dicts / sets / strings
			// / bytes / ranges.
			if md, primOk := vmPrimitiveTypeMetadata(args[0]); primOk {
				metadata = md
				ok = true
			}
		}
		if !ok {
			// className is total: for a primitive without class
			// metadata, return its runtime type name (symmetric
			// with how reflect.typeOf handles instances).
			if fn == "className" {
				return runtime.String{Value: args[0].TypeName()}, nil
			}
			return nil, fmt.Errorf("reflect.%s expects class, got %s", fn, args[0].TypeName())
		}
		switch fn {
		case "fields":
			return vm.reflectOwnFields(args[0])
		case "methods":
			methods := append([]string(nil), metadata.Methods...)
			for _, name := range vm.adoptedDefaultMethodNames(args[0]) {
				if !slices.Contains(methods, name) {
					methods = append(methods, name)
				}
			}
			sort.Strings(methods)
			return bytecodeStringList(methods), nil
		case "staticMethods":
			return bytecodeStringList(metadata.StaticMethods), nil
		case "parent":
			if metadata.Parent == "" {
				return runtime.Null{}, nil
			}
			// Bare name matches the evaluator; the qualifier lives only in metadata for cross-module dispatch.
			return runtime.String{Value: bareClassName(metadata.Parent)}, nil
		case "className":
			if metadata.Name == "" {
				return runtime.Null{}, nil
			}
			return runtime.String{Value: metadata.Name}, nil
		case "interfaces":
			// Bare names match the evaluator; the module qualifier lives only in metadata for cross-module dispatch.
			bare := make([]string, len(metadata.Interfaces))
			for i, name := range metadata.Interfaces {
				bare[i] = bareClassName(name)
			}
			return bytecodeStringList(bare), nil
		}
		return nil, fmt.Errorf("unsupported native call reflect.%s", fn)
	case "constructors":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.constructors expects class")
		}
		result, err := vm.reflectConstructors(args[0])
		if err != nil {
			return nil, err
		}
		class, ok := vm.concreteClassValue(args[0])
		if !ok {
			return result, nil
		}
		return vm.withOverloadParameterClasses(result, class.Module), nil
	case "typeBindings":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.typeBindings expects instance")
		}
		entries := map[string]runtime.DictEntry{}
		putBinding := func(name, typeName string) {
			k := runtime.String{Value: name}
			entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.String{Value: runtime.DisplayTypeText(typeName)}}
		}
		switch v := args[0].(type) {
		case *runtime.Instance:
			for name, typeName := range v.TypeBindings {
				putBinding(name, typeName)
			}
		case *runtime.List:
			if len(runtime.CollectionElementTypes(v)) >= 1 {
				putBinding("T", elementTagBase(runtime.CollectionElementTypes(v)[0]))
			}
		case runtime.Set:
			if len(runtime.CollectionElementTypes(v)) >= 1 {
				putBinding("T", elementTagBase(runtime.CollectionElementTypes(v)[0]))
			}
		case runtime.Dict:
			if len(runtime.CollectionElementTypes(v)) >= 2 {
				putBinding("K", elementTagBase(runtime.CollectionElementTypes(v)[0]))
				putBinding("V", elementTagBase(runtime.CollectionElementTypes(v)[1]))
			}
		default:
			return nil, fmt.Errorf("reflect.typeBindings expects instance or generic collection, got %s", args[0].TypeName())
		}
		return runtime.DictFromEntries(entries, nil), nil
	case "interfaceMethods", "interfaceParents":
		if len(args) != 1 {
			return nil, fmt.Errorf("reflect.%s expects interface", fn)
		}
		iface, ok := vm.reflectInterfaceInfo(args[0])
		if !ok {
			return nil, fmt.Errorf("reflect.%s expects interface, got %s", fn, args[0].TypeName())
		}
		if fn == "interfaceParents" {
			// Bare names, as the evaluator reports them: a qualified parent
			// is stored with its module path.
			parents := make([]string, 0, len(iface.Parents))
			for _, parent := range iface.Parents {
				parents = append(parents, stripModulePrefix(parent))
			}
			sort.Strings(parents)
			return bytecodeStringList(parents), nil
		}
		methods := append([]runtime.FunctionMetadata(nil), iface.Methods...)
		sort.Slice(methods, func(i, j int) bool {
			return strings.ToLower(methods[i].Name) < strings.ToLower(methods[j].Name)
		})
		values := make([]runtime.Value, 0, len(methods))
		module := vm.moduleName
		if value, ok := args[0].(*runtime.Interface); ok {
			module = value.Module
		}
		for _, method := range methods {
			parameters := make([]runtime.ParameterMetadata, len(method.Parameters))
			for i, parameter := range method.Parameters {
				resolved, err := vm.resolveParameterDecorators(parameter, module)
				if err != nil {
					return nil, err
				}
				parameters[i] = resolved
			}
			method.Parameters = parameters
			values = append(values, interfaceMethodMetadataDict(method))
		}
		return &runtime.List{Elements: values}, nil
	default:
		return nil, fmt.Errorf("unsupported native call reflect.%s", fn)
	}
}

func (vm *VM) reflectInterfaceInfo(value runtime.Value) (InterfaceInfo, bool) {
	switch value := value.(type) {
	case *runtime.Interface:
		// An imported interface arrives as its export value; its metadata lives in the declaring chunk.
		name := stripModulePrefix(value.Name)
		if value.Module == vm.moduleName {
			return vm.lookupInterfaceInfo(name)
		}
		if vm.moduleLoader == nil {
			return InterfaceInfo{}, false
		}
		return vm.moduleLoader.LookupModuleInterface(value.Module, name)
	default:
		return InterfaceInfo{}, false
	}
}

func (vm *VM) reflectDoc(value runtime.Value) (string, bool) {
	if metadata, ok := vm.reflectFunctionMetadataValue(value); ok {
		return metadata.Doc, true
	}
	if metadata, ok := vm.reflectClassMetadata(value); ok {
		return metadata.Doc, true
	}
	if iface, ok := vm.reflectInterfaceInfo(value); ok {
		return iface.Doc, true
	}
	if variant, ok := value.(runtime.EnumVariant); ok && variant.Enum != nil {
		return variant.Enum.Doc, true
	}
	return "", false
}

func (vm *VM) reflectLookupNativeCall(fn string, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 && len(args) != 3 {
		return nil, fmt.Errorf("reflect.%s expects value or module and export name", fn)
	}
	var locals runtime.Dict
	if scope, scoped := reflectScopedLookup(args); scoped {
		if name, ok := args[0].(runtime.String); ok {
			if entry, ok := scope.GetStringEntry(name.Value); ok {
				return vm.reflectLookupNativeCall(fn, []runtime.Value{entry.Value, runtime.Null{}, name})
			}
		}
		locals = scope
		args = args[:1]
	}
	if name, ok := args[0].(runtime.String); ok && len(args) == 1 {
		if prefix, member, qualified := strings.Cut(name.Value, "."); qualified {
			// As in the evaluator, a prefix bound to anything but a module is an error, and a bound module is searched directly.
			if bound, ok := vm.reflectNameBinding(prefix, locals); ok {
				if module, isModule := bound.(*runtime.Module); isModule {
					return vm.reflectLookupNativeCall(fn, []runtime.Value{module, runtime.String{Value: member}, name})
				}
				return nil, fmt.Errorf("reflect lookup %q: %s is not a module", name.Value, prefix)
			}
		}
	}
	value := args[0]
	if _, bound := reflectBoundLookup(args); !bound && len(args) >= 2 {
		module, ok := args[0].(*runtime.Module)
		if !ok {
			return nil, fmt.Errorf("reflect.%s qualified lookup expects module, got %s", fn, args[0].TypeName())
		}
		exportName, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("reflect.%s qualified export name must be string", fn)
		}
		exported, ok := vm.moduleExport(module, exportName.Value)
		if !ok {
			if fn == "function" {
				canonical := module.Canonical
				if canonical == "" {
					canonical = module.Name
				}
				if builtin, found := vm.nativeMemberValue(canonical, exportName.Value); found {
					if _, isFn := builtin.(runtime.Function); isFn {
						return builtin, nil
					}
				}
			}
			return runtime.Null{}, nil
		}
		value = exported
	}
	switch fn {
	case "function":
		switch value := value.(type) {
		case runtime.DecoratorTarget:
			if value.Target == "function" || (value.Callable != nil && value.Function != nil) {
				return value, nil
			}
		case runtime.Function, runtime.OverloadedFunction, runtime.BytecodeFunction, runtime.BytecodeClosure:
			return value, nil
		case runtime.String:
			if len(args) >= 2 {
				break
			}
			if prefix, member, qualified := strings.Cut(value.Value, "."); qualified {
				if strings.Contains(member, ".") {
					return runtime.Null{}, nil
				}
				if canonical, imported := vm.topLevelAlias(prefix); imported && vm.moduleLoader != nil {
					module, err := vm.moduleLoader.LoadModule(canonical, "")
					if err != nil || module == nil {
						return runtime.Null{}, nil
					}
					return vm.reflectLookupNativeCall("function", []runtime.Value{module, runtime.String{Value: member}, value})
				}
			}

			if bound, ok := vm.reflectBoundName(value.Value); ok {
				return vm.reflectLookupNativeCall("function", []runtime.Value{bound, runtime.Null{}, value})
			}
			if found, ok := vm.reflectTopLevelFunction(value.Value); ok {
				return found, nil
			}
			if kind, ok := vm.reflectNonValueKind(value.Value); ok {
				return nil, fmt.Errorf("reflect.function %q is %s, not function", value.Value, kind)
			}
			if class, ok := runtime.BuiltinErrorClass(value.Value); ok {
				return vm.reflectLookupNativeCall("function", []runtime.Value{class, runtime.Null{}, value})
			}
			if vm.moduleLoader != nil {
				if found, ok := vm.moduleLoader.FindFunctionByName(value.Value); ok {
					return found, nil
				}
			}
			if class, err := vm.reflectLookupNativeCall("class", []runtime.Value{value}); err == nil {
				switch class.(type) {
				case runtime.BytecodeClass, *runtime.Class:
					return nil, fmt.Errorf("reflect.function %q is %s, not function", value.Value, class.TypeName())
				}
			}
			return runtime.Null{}, nil
		}
		if len(args) >= 2 {
			return nil, fmt.Errorf("reflect.function %q is %s, not function", reflectLookupLabel(args), value.TypeName())
		}
		return nil, fmt.Errorf("reflect.function expects function, got %s", value.TypeName())
	case "class":
		if len(args) >= 2 {
			switch value := value.(type) {
			case runtime.BytecodeClass, *runtime.Class:
			case runtime.DecoratorTarget:
				if value.Target != "class" {
					return nil, fmt.Errorf("reflect.class %q is %s, not class", reflectLookupLabel(args), value.TypeName())
				}
			default:
				return nil, fmt.Errorf("reflect.class %q is %s, not class", reflectLookupLabel(args), value.TypeName())
			}
		}
		switch value := value.(type) {
		case runtime.DecoratorTarget:
			if value.Target == "class" {
				return value, nil
			}
		case runtime.BytecodeClass:
			return value, nil
		case *runtime.Class:
			// Native module class export (e.g. http.Request); the evaluator
			// returns it as-is, so match that.
			return value, nil
		case runtime.String:
			// Look up the class by name in the chunk's class table
			// first; fall back to cross-module search through the
			// module loader so framework helpers can resolve a
			// user-declared class from another module.
			if classIndex, ok := vm.classIndex[strings.ToLower(value.Value)]; ok && vm.chunk.Classes[classIndex].Name == value.Value {
				classInfo := vm.chunk.Classes[classIndex]
				return vm.bytecodeClassFromInfo(classInfo, int64(classIndex)), nil
			}
			if target, imported := vm.importScopeChunk().FromImports[value.Value]; imported {
				if dot := strings.LastIndexByte(target, '.'); dot > 0 {
					if found, ok := vm.classValueInModule(target[:dot], target[dot+1:]); ok {
						return found, nil
					}
					if vm.moduleLoader != nil {
						if module, err := vm.moduleLoader.LoadModule(target[:dot], ""); err == nil && module != nil {
							if module.HasExport(target[dot+1:]) {
								return vm.reflectLookupNativeCall("class", []runtime.Value{module, runtime.String{Value: target[dot+1:]}, value})
							}
						}
					}
				}
			}
			if bound, ok := vm.reflectBoundName(value.Value); ok {
				return vm.reflectLookupNativeCall("class", []runtime.Value{bound, runtime.Null{}, value})
			}
			if found, ok := vm.reflectTopLevelFunction(value.Value); ok {
				return vm.reflectLookupNativeCall("class", []runtime.Value{found, runtime.Null{}, value})
			}
			if kind, ok := vm.reflectNonValueKind(value.Value); ok {
				return nil, fmt.Errorf("reflect.class %q is %s, not class", value.Value, kind)
			}
			if class, ok := runtime.BuiltinErrorClass(value.Value); ok {
				return class, nil
			}
			if vm.moduleLoader != nil {
				if found, ok := vm.moduleLoader.FindClassByName(value.Value); ok {
					// The loader matches case-insensitively; reflect names are exact.
					if class, isClass := found.(runtime.BytecodeClass); !isClass || stripModulePrefix(class.Name) == value.Value {
						return found, nil
					}
				}
			}
			if dot := strings.LastIndexByte(value.Value, '.'); dot > 0 {
				prefix, member := value.Value[:dot], value.Value[dot+1:]
				// A prefix bound by an import names only that module's exports, as in the evaluator.
				if canonical, bound := vm.topLevelAlias(prefix); bound {
					if vm.moduleLoader == nil {
						return runtime.Null{}, nil
					}
					module, err := vm.moduleLoader.LoadModule(canonical, "")
					if err != nil || module == nil {
						return runtime.Null{}, nil
					}
					if !module.HasExport(member) {
						return runtime.Null{}, nil
					}
					return vm.reflectLookupNativeCall("class", []runtime.Value{module, runtime.String{Value: member}, value})
				}
				if found, ok := vm.classValueInModule(prefix, member); ok {
					return found, nil
				}
			}
			return runtime.Null{}, nil
		case *runtime.Instance:
			// A cross-module instance's class lives in its home chunk, not this VM's; resolve module-exactly so the value equals the declaring module's own class value (two same-named classes in different modules must stay distinct).
			if value.Class != nil && value.Class.Module != vm.moduleName && vm.moduleLoader != nil {
				if found, ok := vm.moduleLoader.ClassValueInModule(value.Class.Module, value.Class.Name); ok {
					return found, nil
				}
			}
			classIndex, ok := vm.classIndex[strings.ToLower(value.Class.Name)]
			if !ok {
				if metadata, ok := runtimeClassMetadata(value.Class); ok {
					target := runtime.DecoratorTarget{Target: "class", Module: value.Class.Module, Class: &metadata}
					// The runtime class carries methods/fields but not its
					// class-level decorators when reflected from another module.
					// Pull those from the declaring chunk via the loader so
					// reflect.decorators works cross-module (the runtimeClass
					// metadata path already covers reflect.methods/fields).
					if vm.moduleLoader != nil {
						if found, ok := vm.moduleLoader.FindClassByName(value.Class.Name); ok {
							if bc, ok := found.(runtime.BytecodeClass); ok {
								target.Decorators = bc.Decorators
							}
						}
					}
					return target, nil
				}
				return nil, fmt.Errorf("reflect.class unknown class %s", value.Class.Name)
			}
			classInfo := vm.chunk.Classes[classIndex]
			return vm.bytecodeClassFromInfo(classInfo, int64(classIndex)), nil
		}
		return nil, fmt.Errorf("reflect.class expects class, instance, or name string, got %s", value.TypeName())
	case "interface":
		if len(args) >= 2 {
			if iface, ok := value.(*runtime.Interface); ok {
				return iface, nil
			}
			return nil, fmt.Errorf("reflect.interface %q is %s, not interface", reflectLookupLabel(args), reflectKindName(value))
		}
		switch value := value.(type) {
		case *runtime.Interface:
			return value, nil
		case runtime.String:
			return vm.reflectInterfaceByName(value)
		}
		return nil, fmt.Errorf("reflect.interface expects interface or name string, got %s", value.TypeName())
	default:
		return nil, fmt.Errorf("unsupported reflect lookup %s", fn)
	}
}

// reflectKindName is the evaluator's TypeName for a value the VM may hold as reflect metadata.
func reflectKindName(value runtime.Value) string {
	if target, ok := value.(runtime.DecoratorTarget); ok && target.Target == "class" {
		return "class"
	}
	return value.TypeName()
}

// reflectInterfaceByName resolves an interface name in the order the evaluator's environment and registry see it.
func (vm *VM) reflectInterfaceByName(name runtime.String) (runtime.Value, error) {
	bound := func(value runtime.Value) (runtime.Value, error) {
		return vm.reflectLookupNativeCall("interface", []runtime.Value{value, runtime.Null{}, name})
	}
	scope := vm.importScopeChunk()
	for _, info := range scope.Interfaces {
		if info.Name == name.Value {
			return vm.buildRuntimeInterface(info.Name, map[string]bool{}), nil
		}
	}
	if target, imported := scope.FromImports[name.Value]; imported && vm.moduleLoader != nil {
		if module, member, ok := splitQualifiedClassName(target); ok {
			if loaded, err := vm.moduleLoader.LoadModule(module, ""); err == nil && loaded != nil {
				if exported, ok := vm.moduleExport(loaded, member); ok {
					return bound(exported)
				}
			}
		}
	}
	if value, ok := vm.reflectBoundName(name.Value); ok {
		return bound(value)
	}
	if value, ok := vm.reflectTopLevelFunction(name.Value); ok {
		return bound(value)
	}
	if classIndex, ok := vm.classIndex[strings.ToLower(name.Value)]; ok && vm.chunk.Classes[classIndex].Name == name.Value {
		return bound(vm.bytecodeClassFromInfo(vm.chunk.Classes[classIndex], int64(classIndex)))
	}
	if _, ok := vm.topLevelAlias(name.Value); ok {
		return nil, fmt.Errorf("reflect.interface %q is module, not interface", name.Value)
	}
	if class, ok := runtime.BuiltinErrorClass(name.Value); ok {
		return bound(class)
	}
	if finder, ok := vm.moduleLoader.(interfaceFinder); ok {
		if module, info, found := finder.FindInterfaceByName(name.Value); found {
			return vm.interfaceValueIn(module, info), nil
		}
	}
	dot := strings.LastIndexByte(name.Value, '.')
	if dot <= 0 {
		return runtime.Null{}, nil
	}
	prefix, member := name.Value[:dot], name.Value[dot+1:]
	if canonical, imported := vm.topLevelAlias(prefix); imported {
		if vm.moduleLoader == nil {
			return runtime.Null{}, nil
		}
		loaded, err := vm.moduleLoader.LoadModule(canonical, "")
		if err != nil || loaded == nil {
			return runtime.Null{}, nil
		}
		exported, ok := vm.moduleExport(loaded, member)
		if !ok {
			return runtime.Null{}, nil
		}
		return bound(exported)
	}
	if info, ok := vm.remoteInterface(prefix, member); ok && info.Name == member {
		return vm.interfaceValueIn(prefix, info), nil
	}
	return runtime.Null{}, nil
}

type interfaceFinder interface {
	FindInterfaceByName(name string) (string, InterfaceInfo, bool)
}

// interfaceValueIn is the value module's own code gets for the interface info describes.
func (vm *VM) interfaceValueIn(module string, info InterfaceInfo) runtime.Value {
	if module == vm.moduleName {
		return vm.buildRuntimeInterface(info.Name, map[string]bool{})
	}
	if module == "" {
		return &runtime.Interface{Name: info.Name, TypeParameters: info.TypeParameters}
	}
	iface := vm.buildRuntimeInterface(module+"."+info.Name, map[string]bool{})
	iface.Name = info.Name
	return iface
}

// reflectBoundLookup reports the (value, null, name) form: a value the name was already resolved to.
func reflectBoundLookup(args []runtime.Value) (runtime.Value, bool) {
	if len(args) != 3 {
		return nil, false
	}
	if _, ok := args[1].(runtime.Null); !ok {
		return nil, false
	}
	return args[0], true
}

// reflectScopedLookup reports the (argument, locals) form a computed reflect argument compiles to inside a scope with locals.
func reflectScopedLookup(args []runtime.Value) (runtime.Dict, bool) {
	if len(args) != 2 {
		return runtime.Dict{}, false
	}
	locals, ok := args[1].(runtime.Dict)
	return locals, ok
}

func (vm *VM) reflectModuleCall(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("reflect.module expects exactly one argument")
	}
	if module, ok := args[0].(*runtime.Module); ok {
		if len(args) == 2 {
			if alias, ok := args[1].(runtime.String); ok {
				return module.BoundAs(alias.Value), nil
			}
		}
		return module, nil
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("reflect.module argument must be a module value or name string")
	}
	locals, _ := reflectScopedLookup(args)
	bound, found, err := vm.reflectScopeValue(name.Value, locals)
	if err != nil {
		return nil, err
	}
	if !found {
		return runtime.Null{}, nil
	}
	module, ok := bound.(*runtime.Module)
	if !ok {
		return nil, fmt.Errorf("reflect.module %q is %s, not module", name.Value, bound.TypeName())
	}
	return module, nil
}

// reflectScopeValue is what a plain or module-qualified name refers to, native modules included.
func (vm *VM) reflectScopeValue(name string, locals runtime.Dict) (runtime.Value, bool, error) {
	if prefix, member, qualified := strings.Cut(name, "."); qualified {
		bound, found, err := vm.reflectScopeValue(prefix, locals)
		if err != nil || !found {
			return nil, false, err
		}
		module, ok := bound.(*runtime.Module)
		if !ok {
			return nil, false, fmt.Errorf("reflect lookup %q: %s is not a module", name, prefix)
		}
		value, found := vm.moduleExport(module, member)
		return value, found, nil
	}
	_, local := locals.GetStringEntry(name)
	if kind, ok := vm.reflectNonValueKind(name); ok && kind == "interface" && !local {
		return nil, false, fmt.Errorf("reflect.module %q is interface, not module", name)
	}
	if bound, ok := vm.reflectNameBinding(name, locals); ok {
		return bound, true, nil
	}
	if canonical, imported := vm.topLevelAlias(name); imported {
		if module, ok := vm.moduleValue(canonical); ok {
			return module.BoundAs(name), true, nil
		}
	}
	return nil, false, nil
}

// topLevelAlias is the module an alias names outside any body that imports it.
func (vm *VM) topLevelAlias(name string) (string, bool) {
	chunk := vm.importScopeChunk()
	if canonical, inBody := chunk.BodyAliases[name]; inBody {
		return canonical, canonical != ""
	}
	if canonical, ok := chunk.HiddenAliases[name]; ok {
		return canonical, true
	}
	canonical, ok := chunk.ModuleAliases[name]
	return canonical, ok
}

// moduleValue loads a module, or builds the value of a native one where there is no loader.
func (vm *VM) moduleValue(canonical string) (*runtime.Module, bool) {
	if vm.moduleLoader != nil {
		if module, err := vm.moduleLoader.LoadModule(canonical, ""); err == nil && module != nil {
			return module, true
		}
	}
	if native.IsNativeModule(canonical) {
		return &runtime.Module{Name: canonical, Canonical: canonical, Exports: map[string]runtime.Value{}}, true
	}
	return nil, false
}

// reflectNameBinding is what name refers to in the running module's scope, as the evaluator's environment lookup sees it.
func (vm *VM) reflectNameBinding(name string, locals runtime.Dict) (runtime.Value, bool) {
	if entry, ok := locals.GetStringEntry(name); ok {
		if module, isModule := entry.Value.(*runtime.Module); isModule && module.Name == "" {
			return module.BoundAs(name), true
		}
		return entry.Value, true
	}
	if bound, ok := vm.reflectBoundName(name); ok {
		return bound, true
	}
	if found, ok := vm.reflectTopLevelFunction(name); ok {
		return found, true
	}
	if classIndex, ok := vm.classIndex[strings.ToLower(name)]; ok && vm.chunk.Classes[classIndex].Name == name {
		return vm.bytecodeClassFromInfo(vm.chunk.Classes[classIndex], int64(classIndex)), true
	}
	for _, iface := range vm.importScopeChunk().Interfaces {
		if iface.Name == name {
			return runtime.String{Value: name}, true
		}
	}
	if class, ok := runtime.BuiltinErrorClass(name); ok {
		return class, true
	}
	return nil, false
}

// reflectNonValueKind names an interface or native module declared in the running module, which reflect.function and reflect.class reject by kind.
func (vm *VM) reflectNonValueKind(name string) (string, bool) {
	scope := vm.importScopeChunk()
	for _, iface := range scope.Interfaces {
		if iface.Name == name {
			return "interface", true
		}
	}
	if _, ok := vm.topLevelAlias(name); ok {
		return "module", true
	}
	return "", false
}

// reflectTopLevelFunction is the value a top-level function of the running module evaluates to by name.
func (vm *VM) reflectTopLevelFunction(name string) (runtime.Value, bool) {
	if vm.curMod == nil {
		return nil, false
	}
	indices, ok := vm.curMod.Chunk.FunctionNames[name]
	if !ok || len(indices) == 0 {
		return nil, false
	}
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return nil, false
		}
	}
	if len(indices) > 1 {
		return vm.overloadedValue(indices), true
	}
	index := indices[0]
	if vm.curMod.Chunk.Functions[index].SourceOrderDecorated {
		if len(vm.pendingDecorations) > 0 && vm.pendingDecorations[index] {
			return vm.bytecodeFunctionValue(index, true), true
		}
		if decorated, ok := vm.decoratedFunc(index); ok {
			return decorated, true
		}
	}
	return runtime.BytecodeClosure{FunctionIndex: index, Name: vm.curMod.Chunk.Functions[index].Name, Module: vm.moduleName, Upvalues: []runtime.Value{}}, true
}

// reflectLookupLabel is the name a qualified or bound reflect lookup was asked for, as written.
func reflectLookupLabel(args []runtime.Value) string {
	if len(args) == 3 {
		if requested, ok := args[2].(runtime.String); ok {
			return requested.Value
		}
	}
	return args[0].(*runtime.Module).Name + "." + args[1].(runtime.String).Value
}

// reflectBoundName reads the current module's top-level binding of name, as the evaluator's environment lookup does.
func (vm *VM) reflectBoundName(name string) (runtime.Value, bool) {
	if vm.curMod == nil {
		return nil, false
	}
	for slot, global := range vm.curMod.Chunk.GlobalNames {
		if global != name {
			continue
		}
		value, err := vm.getGlobal(int64(slot))
		if err != nil {
			return nil, false
		}
		return value, true
	}
	return nil, false
}

func (vm *VM) reflectMethodNativeCall(fn string, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.%s expects class and method name", fn)
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("reflect.%s method name must be string", fn)
	}
	if class, ok := args[0].(*runtime.Class); ok && runtime.IsBuiltinErrorClassValue(class) {
		return runtime.Null{}, nil
	}
	key := strings.ToLower(name.Value)
	if strings.HasPrefix(key, "~") && fn == "method" {
		return vm.reflectDestructor(args[0], name.Value), nil
	}
	var class runtime.BytecodeClass
	var instance *runtime.Instance
	switch value := args[0].(type) {
	case runtime.EnumVariant:
		if fn == "staticMethod" {
			return nil, fmt.Errorf("reflect.%s expects class or instance, got %s", fn, value.TypeName())
		}
		return vm.reflectEnumMethod(value, key), nil
	case *runtime.EnumDef:
		if fn == "staticMethod" {
			return nil, fmt.Errorf("reflect.%s expects class or instance, got %s", fn, value.TypeName())
		}
		return vm.reflectUnboundEnumMethod(value, key), nil
	case runtime.BytecodeClass:
		class = vm.canonicalClassValue(value)
	case *runtime.Instance:
		instance = value
		if value.Class.Module != vm.moduleName {
			if target, ok := vm.reflectedRuntimeInstanceMethod(fn, key, value); ok {
				return target, nil
			}
			if target, ok := vm.reflectInheritedDefault(fn, value.Class.Module, value.Class.Name, key, value); ok {
				return target, nil
			}
			return runtime.Null{}, nil
		}
		if len(value.Class.Methods[key]) == 0 && len(value.Class.MethodMetadata[key]) == 0 {
			if target, ok := vm.reflectedRuntimeInstanceMethod(fn, key, value); ok {
				return target, nil
			}
		}
		classIndex, ok := vm.classIndex[strings.ToLower(value.Class.Name)]
		if !ok {
			if target, ok := vm.reflectedRuntimeInstanceMethod(fn, key, value); ok {
				return target, nil
			}
			if value.Class.Module != vm.moduleName {
				return runtime.Null{}, nil
			}
			return nil, fmt.Errorf("reflect.%s unknown class %s", fn, value.Class.Name)
		}
		classInfo := vm.chunk.Classes[classIndex]
		class = runtime.BytecodeClass{
			Module:           vm.moduleName,
			Name:             classInfo.Name,
			Doc:              classInfo.Doc,
			Index:            int64(classIndex),
			Decorators:       classInfo.ReflectionDecorators(),
			MethodDecorators: classInfo.MethodDecorators,
			StaticDecorators: classInfo.StaticDecorators,
			MethodMetadata:   vm.classFunctionMetadata(classInfo.Methods, "method", 1),
			StaticMetadata:   vm.classFunctionMetadata(classInfo.StaticMethods, "staticMethod", 0),
		}
	default:
		return nil, fmt.Errorf("reflect.%s expects class or instance, got %s", fn, args[0].TypeName())
	}
	target := "method"
	decorators := []runtime.DecoratorMetadata(nil)
	var callable runtime.Value
	if fn == "staticMethod" {
		target = "staticMethod"
		decorators = class.StaticDecorators[key]
		callable = vm.reflectStaticMethodCallable(class, key, name.Value)
	} else {
		decorators = class.MethodDecorators[key]
		if instance != nil {
			callable = vm.reflectBoundMethodCallable(class, key, args[1].(runtime.String).Value, instance)
		}
	}
	metadata := classMethodMetadata(class, key, fn == "staticMethod")
	if decorators == nil && metadata == nil && callable == nil {
		if target, ok := vm.reflectInheritedDefault(fn, class.Module, class.Name, key, instance); ok {
			return target, nil
		}
		if instance == nil {
			if parent, ok := vm.resolveParentClassValue(class); ok {
				result, err := vm.reflectMethodNativeCall(fn, []runtime.Value{parent, args[1]})
				if fn == "staticMethod" && err == nil {
					result = vm.receiverStaticTarget(result, class, name.Value)
				}
				return result, err
			}
		}
		return runtime.Null{}, nil
	}
	return runtime.DecoratorTarget{Target: target, Module: class.Module, Decorators: firstOverloadDecorators(decorators), Function: metadata, Callable: callable}, nil
}

// withUnboundMethodCallable makes a method reflected from a class callable with the receiver as its first argument, as on the evaluator.
func (vm *VM) withUnboundMethodCallable(result runtime.Value, args []runtime.Value) runtime.Value {
	target, ok := result.(runtime.DecoratorTarget)
	if !ok || target.Callable != nil || target.Function == nil {
		return result
	}
	class, ok := args[0].(runtime.BytecodeClass)
	if !ok {
		return result
	}
	name := args[1].(runtime.String)
	module := class.Module
	if module == "" {
		module = vm.moduleName
	}
	call := func(caller any, callArgs []runtime.Value, names []string) (runtime.Value, error) {
		invoker := vm.invokerOr(caller)
		got := "no arguments"
		if len(callArgs) > 0 {
			got = callArgs[0].TypeName()
			receiver, ok := callArgs[0].(*runtime.Instance)
			if ok && receiver != nil && (len(names) == 0 || names[0] == "") && runtime.InstanceClassMatchesExact(receiver.Class, module, class.Name) {
				bound, err := invoker.reflectMethodNativeCall("method", []runtime.Value{receiver, name})
				if err != nil {
					return nil, err
				}
				if method, ok := bound.(runtime.DecoratorTarget); ok && method.Callable != nil {
					if len(names) == 0 {
						return invoker.callCallable(method.Callable, callArgs[1:])
					}
					return invoker.callWithNames(method, callArgs[1:], names[1:])
				}
			}
		}
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s.%s expects a %s instance as its first argument, got %s", class.Name, name.Value, class.Name, got)}
	}
	vm.noteEscape()
	target.Callable = runtime.Function{
		Identity: runtime.NewFunctionIdentity(),
		Name:     target.Function.Name,
		Native: func(_ *runtime.Instance, callArgs []runtime.Value) (runtime.Value, error) {
			return call(nil, callArgs, nil)
		},
		NativeFrom: func(caller any, _ *runtime.Instance, callArgs []runtime.Value) (runtime.Value, error) {
			return call(caller, callArgs, nil)
		},
		NativeNamed: call,
	}
	return target
}

// reflectInheritedDefault describes the interface default className inherits for key, bound to instance when one is given.
func (vm *VM) reflectInheritedDefault(fn, module, className, key string, instance *runtime.Instance) (runtime.Value, bool) {
	if fn != "method" {
		return nil, false
	}
	var resolved runtime.BytecodeFunction
	var ok bool
	if module == vm.moduleName {
		resolved, ok = vm.ResolveMethodValue(className, key)
	} else if vm.moduleLoader != nil {
		resolved, ok = vm.moduleLoader.ResolveMethodValue(module, className, key, vm)
	}
	if !ok || resolved.ReceiverClass == "" {
		return nil, false
	}
	info, found := vm.functionInfoIn(resolved.Module, resolved.Index)
	if !found {
		return nil, false
	}
	name := info.Name[strings.LastIndexByte(info.Name, '.')+1:]
	metadata := bytecodeFunctionMetadata(bytecodeFunctionFromInfo(info, resolved.Index, resolved.Module, false))
	metadata.Name = name
	metadata.Target = "method"
	metadata.Parameters = parameterMetadataFromFunctionInfo(info, 1)
	var callable runtime.Value
	if instance != nil {
		callable = vm.bindMethodValueAs(instance, resolved.Module, resolved.Index, resolved.ReceiverClass, name)
	}
	decorators := append([]runtime.DecoratorMetadata{}, metadata.Decorators...)
	return runtime.DecoratorTarget{Target: "method", Module: resolved.Module, Decorators: decorators, Function: metadata, Callable: callable}, true
}

func (vm *VM) reflectBoundMethodCallable(class runtime.BytecodeClass, key, name string, instance *runtime.Instance) runtime.Value {
	if class.Index < 0 || int(class.Index) >= len(vm.chunk.Classes) {
		return nil
	}
	indices := vm.chunk.Classes[class.Index].Methods[key]
	if len(indices) == 0 {
		return nil
	}
	classInfo := vm.chunk.Classes[class.Index]
	if merged, ok := vm.inheritedOverloadSet(&classInfo, key, false); ok {
		indices = merged
	}
	if value, ok := vm.instanceMethodValue(instance, name); ok {
		return value
	}
	call := func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		invoker := vm.invokerOr(caller)
		if invoker.moduleName != vm.moduleName && invoker.moduleLoader != nil {
			return invoker.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, key, instance, args, invoker)
		}
		if result, err, foreign := invoker.callForeignOverload(Instruction{}, &classInfo, indices, instance, key, args, nil); foreign {
			return result, err
		}
		functionIndex, err := invoker.reflectedOverload(plainOverload(key), indices, args, 1)
		if err != nil {
			return nil, err
		}
		if err := invoker.ensureCallableDecorators(); err != nil {
			return nil, err
		}
		if decorated, ok := invoker.decoratedFunc(functionIndex); ok {
			return invoker.callDecoratedMethod(functionIndex, decorated, args, instance)
		}
		callArgs := append([]runtime.Value{instance}, args...)
		return invoker.CallFunctionRaw(functionIndex, callArgs)
	}
	vm.noteEscape()
	return runtime.Function{
		Identity: runtime.NewFunctionIdentity(),
		Name:     key,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return call(nil, nil, args)
		},
		NativeFrom: call,
		Rebinding: &runtime.MethodRebinding{Receiver: instance, Rebind: func(copy runtime.Value) (runtime.Function, bool) {
			receiver, ok := copy.(*runtime.Instance)
			if !ok {
				return runtime.Function{}, false
			}
			rebuilt, ok := vm.reflectBoundMethodCallable(class, key, name, receiver).(runtime.Function)
			return rebuilt, ok
		}},
	}
}

// reflectedOverload leaves a lone overload's argument errors to the call itself, so they read as a direct call's.
func (vm *VM) reflectedOverload(key overloadName, indices []int64, args []runtime.Value, paramOffset int) (int64, error) {
	if len(indices) == 1 {
		return indices[0], nil
	}
	return vm.selectRuntimeFunction(Instruction{}, key, indices, args, paramOffset)
}

func (vm *VM) reflectedRuntimeInstanceMethod(fn, key string, instance *runtime.Instance) (runtime.Value, bool) {
	if fn == "staticMethod" || instance == nil || instance.Class == nil {
		return runtime.Null{}, false
	}
	metadata := runtime.FunctionMetadata{}
	var methods []runtime.Function
	owner := instance.Class
	overloadCount := 0
	for class := instance.Class; class != nil; class = class.Parent {
		methods = class.Methods[key]
		overloads := class.MethodMetadata[key]
		if len(methods) > 0 || len(overloads) > 0 {
			if len(overloads) > 0 {
				metadata = overloads[0]
				overloadCount = len(overloads)
			}
			owner = class
			break
		}
	}
	if len(methods) == 0 && metadata.Name == "" {
		return runtime.Null{}, false
	}
	decorators := append([]runtime.DecoratorMetadata(nil), metadata.Decorators...)
	var callable runtime.Value
	if len(methods) > 0 {
		method := methods[0]
		loader := vm.moduleLoader
		callable = runtime.Function{
			Identity: runtime.NewFunctionIdentity(),
			Name:     metadata.Name,
			Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				if method.Native == nil {
					return nil, fmt.Errorf("reflected method is not callable")
				}
				return method.Native(instance, args)
			},
			NativeNamed: func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
				if loader == nil || instance.Class == nil {
					if method.Native == nil {
						return nil, fmt.Errorf("reflected method is not callable")
					}
					return method.Native(instance, args)
				}
				invoker, _ := caller.(*VM)
				return loader.CallModuleMethodNamed(instance.Class.Module, instance.Class.Name, key, instance, args, names, invoker)
			},
		}
		if _, _, bytecodeMethod := methodFirstOverload(loader, instance, key); bytecodeMethod {
			f := callable.(runtime.Function)
			f.MethodTarget = nil
			hosted := func(host any, args []runtime.Value, names []string) (runtime.Value, error) {
				caller, _ := host.(*VM)
				if len(names) > 0 {
					return loader.CallModuleMethodNamed(instance.Class.Module, instance.Class.Name, key, instance, args, names, caller)
				}
				return loader.CallModuleMethod(instance.Class.Module, instance.Class.Name, key, instance, args, caller)
			}
			f.BridgeInvoke = func(host any, args []runtime.Value) (runtime.Value, error) { return hosted(host, args, nil) }
			f.NativeTyped = func(host any, args []runtime.Value, names []string, _ []string) (runtime.Value, error) {
				return hosted(host, args, names)
			}
			callable = f
		} else if method.NativeFrom != nil {
			callable = nativeClassMethodValue(method, instance)
		}
		if overloadCount == 1 {
			if value, ok := vm.instanceMethodValue(instance, key); ok {
				callable = value
			}
		}
	}
	if metadata.Name == "" {
		metadata.Name = key
	}
	if overloadCount > 1 {
		metadata.DefLine, metadata.DefColumn = 0, 0
		metadata.Overloads = vm.methodOverloadForms(instance.Class.Module, instance.Class.Name, key, false)
	}
	return runtime.DecoratorTarget{Target: "method", Module: owner.Module, Decorators: decorators, Function: &metadata, Callable: callable}, true
}

// instanceMethodValue is the bound value `instance.name` evaluates to, whose calls report argument errors as a direct call does.
func (vm *VM) instanceMethodValue(instance *runtime.Instance, name string) (runtime.Value, bool) {
	if classInfo, ok := vm.classInfo(instance.Class.Name); ok && instance.Class.Module == vm.moduleName {
		return vm.bindLocalMethod(instance, classInfo, name)
	}
	return vm.bindCrossModuleMethod(instance, name)
}

func methodFirstOverload(loader ModuleLoader, instance *runtime.Instance, key string) (string, int64, bool) {
	if loader == nil || instance.Class == nil {
		return "", 0, false
	}
	return loader.MethodFirstOverload(instance.Class.Module, instance.Class.Name, key)
}

func (vm *VM) reflectStaticMethodCallable(class runtime.BytecodeClass, key, display string) runtime.Value {
	identity := runtime.StableFunctionIdentity("reflect-static:" + class.Module + "." + class.Name + "." + key)
	// A "" module is the entry chunk; foreign whenever this VM is an imported module, so route through the loader (which resolves "" to the main chunk).
	if class.Module != vm.moduleName {
		if vm.moduleLoader == nil || len(class.StaticMetadata[key]) == 0 {
			return nil
		}
		vm.noteEscape()
		if len(class.StaticMetadata[key]) == 1 {
			if value, ok := vm.moduleLoader.StaticMethodValueForModuleClass(class.Module, class.Name, key); ok {
				var origin runtime.Value
				if closure, ok := value.(runtime.BytecodeClosure); ok {
					origin = closure
				}
				return runtime.Function{
					Identity:     identity,
					Name:         key,
					BridgeOrigin: origin,
					Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
						return vm.callCallable(value, args)
					},
					NativeFrom: func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
						return vm.invokerOr(caller).callCallable(value, args)
					},
					NativeNamed: vm.namedStaticCall(value),
				}
			}
		} else if fn, ok := vm.staticMemberFunction(class, key); ok {
			return fn
		}
		return runtime.Function{
			Identity: identity,
			Name:     key,
			Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				return vm.moduleLoader.CallModuleStaticMethod(class, key, vm.moduleCallArgs(args), vm)
			},
			NativeFrom: func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				invoker := vm.invokerOr(caller)
				return vm.moduleLoader.CallModuleStaticMethod(class, key, invoker.moduleCallArgs(args), invoker)
			},
		}
	}
	if class.Index < 0 || int(class.Index) >= len(vm.chunk.Classes) {
		return nil
	}
	indices := vm.chunk.Classes[class.Index].StaticMethods[key]
	if merged, ok := vm.inheritedOverloadSet(&vm.chunk.Classes[class.Index], key, true); ok {
		indices = merged
	}
	if len(indices) == 0 {
		return nil
	}
	if vm.memberOverloadCount(vm.moduleName, class.Name, key, true) > 1 {
		if fn, ok := vm.staticMemberFunction(class, key); ok {
			return fn
		}
	}
	call := func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		invoker := vm.invokerOr(caller)
		if invoker.moduleName != vm.moduleName && invoker.moduleLoader != nil {
			return invoker.moduleLoader.CallModuleStaticMethod(class, key, args, invoker)
		}
		functionIndex, err := invoker.reflectedOverload(staticOverload(class.Name, display), indices, args, 0)
		if err != nil {
			return nil, err
		}
		if err := invoker.ensureCallableDecorators(); err != nil {
			return nil, err
		}
		if decorated, ok := invoker.decoratedFunc(functionIndex); ok {
			return invoker.callCallable(decorated, args)
		}
		return invoker.CallFunctionRaw(functionIndex, args)
	}
	vm.noteEscape()
	return runtime.Function{
		Identity:     identity,
		Name:         key,
		BridgeOrigin: vm.plainStaticOrigin(indices),
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return call(nil, nil, args)
		},
		NativeFrom:  call,
		NativeNamed: vm.namedStaticCall(vm.staticMethodValue(indices)),
	}
}

// namedStaticCall calls a static method's plain value, which carries the signature named arguments bind to.
func (vm *VM) namedStaticCall(member runtime.Value) func(any, []runtime.Value, []string) (runtime.Value, error) {
	return func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
		return vm.invokerOr(caller).callWithNames(member, args, names)
	}
}

// staticMemberFunction is the overload-set value `Class.name` evaluates to, which a reflected overloaded static must be identical to.
func (vm *VM) staticMemberFunction(class runtime.BytecodeClass, name string) (runtime.Function, bool) {
	var value runtime.Value
	if class.Module == vm.moduleName {
		if class.Index < 0 || int(class.Index) >= len(vm.curMod.Chunk.Classes) {
			return runtime.Function{}, false
		}
		found, ok, err := vm.resolveStaticMember(class.Index, name)
		if err != nil || !ok {
			return runtime.Function{}, false
		}
		value = found
	} else if vm.moduleLoader != nil {
		found, ok := vm.moduleLoader.StaticMethodValueForModuleClass(class.Module, class.Name, name)
		if !ok {
			return runtime.Function{}, false
		}
		value = found
	}
	fn, ok := value.(runtime.Function)
	return fn, ok && fn.Identity != nil
}

// plainStaticOrigin is the value `Class.name` yields for a single undecorated static method, which its reflected callable must compare equal to.
func (vm *VM) plainStaticOrigin(indices []int64) runtime.Value {
	if len(indices) != 1 || int(indices[0]) < 0 || int(indices[0]) >= len(vm.curMod.Chunk.Functions) {
		return nil
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil
	}
	if _, decorated := vm.decoratedFuncs[indices[0]]; decorated {
		return nil
	}
	return runtime.BytecodeClosure{FunctionIndex: indices[0], Name: vm.curMod.Chunk.Functions[indices[0]].Name, Module: vm.moduleName}
}

// receiverStaticTarget dispatches a reflected inherited static overload set through the receiver class, so a failed selection names it.
func (vm *VM) receiverStaticTarget(result runtime.Value, class runtime.BytecodeClass, name string) runtime.Value {
	target, ok := result.(runtime.DecoratorTarget)
	if !ok || target.Callable == nil || vm.memberOverloadCount(class.Module, class.Name, name, true) <= 1 {
		return result
	}
	if member, ok := vm.staticMemberFunction(class, name); ok {
		target.Callable = member
		return target
	}
	if class.Module != vm.moduleName && vm.moduleLoader == nil {
		return result
	}
	if class.Module == vm.moduleName && (class.Index < 0 || int(class.Index) >= len(vm.chunk.Classes)) {
		return result
	}
	call := func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		invoker := vm.invokerOr(caller)
		if invoker.moduleName == class.Module {
			return invoker.CallStaticMethod(class.Index, name, args)
		}
		return invoker.moduleLoader.CallModuleStaticMethod(class, name, invoker.moduleCallArgs(args), invoker)
	}
	display := name
	if target.Function != nil && strings.EqualFold(target.Function.Name, name) {
		display = target.Function.Name
	}
	vm.noteEscape()
	target.Callable = runtime.Function{
		Identity: runtime.StableFunctionIdentity("reflect-static:" + class.Module + "." + class.Name + "." + strings.ToLower(name)),
		Name:     display,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return call(nil, nil, args)
		},
		NativeFrom: call,
	}
	return target
}

func reflectDecoratorTarget(value runtime.Value) (runtime.DecoratorTarget, bool) {
	switch value := value.(type) {
	case runtime.DecoratorTarget:
		return value, true
	case runtime.BytecodeFunction:
		return runtime.DecoratorTarget{Target: "function", Module: value.Module, Decorators: value.Decorators, Function: bytecodeFunctionMetadata(value)}, true
	case runtime.BytecodeClass:
		return runtime.DecoratorTarget{Target: "class", Module: value.Module, Decorators: value.Decorators}, true
	case runtime.Function:
		// A module-boundary bridge wrapper carries the source function's metadata; natives have none.
		target := runtime.DecoratorTarget{Target: "function"}
		if value.Metadata != nil {
			target.Module = value.Metadata.Module
			target.Decorators = value.Metadata.Decorators
			target.Function = value.Metadata
		}
		return target, true
	default:
		return runtime.DecoratorTarget{}, false
	}
}

// reflectLocation returns the source position of a function or class
// declaration as `{module: string, line: int, column: int}`. Returns
// null when the value has no recorded location (native stdlib, etc.).
func (vm *VM) reflectLocation(value runtime.Value) (runtime.Value, error) {
	if module, line, column, ok := vm.valueLocation(value); ok {
		return makeLocationDict(vm.reportedModuleName(module), line, column), nil
	}
	return runtime.Null{}, nil
}

// entryModuleNamer is a loader that knows the entry chunk's declared module name.
type entryModuleNamer interface {
	EntryDeclaredModule() (string, bool)
}

// reportedModuleName names the entry module, which runs as "", by its `module X;` declaration as a built binary does.
func (vm *VM) reportedModuleName(module string) string {
	if module != "" {
		return module
	}
	if namer, ok := vm.moduleLoader.(entryModuleNamer); ok {
		if name, known := namer.EntryDeclaredModule(); known {
			return name
		}
	}
	if vm.moduleName == "" {
		return vm.chunk.DeclaredModule
	}
	return ""
}

func (vm *VM) valueLocation(value runtime.Value) (string, int64, int64, bool) {
	if closure, ok := value.(runtime.BytecodeClosure); ok && vm.closureIsOverloadedStatic(closure) {
		return "", 0, 0, false
	}
	value = vm.resolveClosureFunction(value)
	switch v := value.(type) {
	case runtime.Function:
		if v.Metadata != nil && (v.Metadata.DefLine != 0 || v.Metadata.DefColumn != 0) {
			return vm.declaredOrDecoratedLocation(v.Metadata.Module, v.Metadata.DefLine, v.Metadata.DefColumn)
		}
		if v.DefinitionLine != 0 || v.DefinitionColumn != 0 {
			return vm.declaredOrDecoratedLocation(v.DefinitionModule, int64(v.DefinitionLine), int64(v.DefinitionColumn))
		}
	case runtime.BytecodeFunction:
		if (v.DefLine != 0 || v.DefColumn != 0) && !v.Raw && len(v.Decorators) > 0 {
			return vm.declaredOrDecoratedLocation(v.Module, v.DefLine, v.DefColumn)
		}
		if v.DefLine != 0 || v.DefColumn != 0 {
			return v.Module, v.DefLine, v.DefColumn, true
		}
	case runtime.OverloadedFunction:
		// A decorated function's binding holds the decorator's result as its only callable.
		if len(v.Callables) == 1 && v.Callables[0] != nil {
			return vm.valueLocation(v.Callables[0])
		}
	case runtime.BytecodeClass:
		v = vm.canonicalClassValue(v)
		if v.DefLine != 0 || v.DefColumn != 0 {
			return v.Module, v.DefLine, v.DefColumn, true
		}
	case runtime.DecoratorTarget:
		if v.Function != nil && (v.Function.DefLine != 0 || v.Function.DefColumn != 0) {
			return vm.declaredOrDecoratedLocation(v.Function.Module, v.Function.DefLine, v.Function.DefColumn)
		}
		if v.Class != nil && (v.Class.DefLine != 0 || v.Class.DefColumn != 0) {
			return v.Class.Module, v.Class.DefLine, v.Class.DefColumn, true
		}
	case *runtime.Interface:
		info, ok := vm.reflectInterfaceInfo(v)
		if ok && (info.DefLine != 0 || info.DefColumn != 0) {
			return v.Module, info.DefLine, info.DefColumn, true
		}
	case *runtime.EnumDef:
		if v.DefLine != 0 || v.DefColumn != 0 {
			return v.Module, v.DefLine, v.DefColumn, true
		}
	case runtime.EnumVariant:
		if v.Enum != nil {
			return vm.valueLocation(v.Enum)
		}
	case *runtime.Instance:
		if v == nil || v.Class == nil {
			return "", 0, 0, false
		}
		if classInfo, ok := vm.classInfo(v.Class.Name); ok && (classInfo.DefLine != 0 || classInfo.DefColumn != 0) {
			return v.Class.Module, classInfo.DefLine, classInfo.DefColumn, true
		}
	}
	return "", 0, 0, false
}

// declaredOrDecoratedLocation reports a declaration's position, or where the value a callable decorator put in its place was defined.
func (vm *VM) declaredOrDecoratedLocation(module string, line, column int64) (string, int64, int64, bool) {
	if vm.ownsModule(module) {
		if m, l, c, ok := vm.DecoratedLocation(line, column); ok {
			return m, l, c, true
		}
	} else if vm.moduleLoader != nil {
		if m, l, c, ok := vm.moduleLoader.DecoratedLocation(module, line, column, vm); ok {
			return m, l, c, true
		}
	}
	return module, line, column, true
}

// DecoratedLocation reports where the value a callable decorator put in place of this module's declaration at line:column was defined.
func (vm *VM) DecoratedLocation(line, column int64) (string, int64, int64, bool) {
	for index := range vm.decoratedFuncs {
		if int(index) >= len(vm.curMod.Chunk.Functions) {
			continue
		}
		info := vm.curMod.Chunk.Functions[index]
		if info.DefLine != line || info.DefColumn != column {
			continue
		}
		decorated, _ := vm.decoratedFunc(index)
		if set, ok := decorated.(runtime.OverloadedFunction); ok && len(set.Callables) == 1 && len(set.Indices) == 1 && set.Indices[0] == index {
			decorated = set.Callables[0]
		}
		if m, l, c, ok := vm.valueLocation(decorated); ok && (l != line || c != column) {
			return m, l, c, true
		}
	}
	return "", 0, 0, false
}

func makeLocationDict(module string, line, column int64) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	putBytecodeDict(entries, "module", runtime.String{Value: module})
	putBytecodeDict(entries, "line", runtime.NewInt64(line))
	putBytecodeDict(entries, "column", runtime.NewInt64(column))
	return runtime.DictFromEntries(entries, nil)
}

// reflectFunctionMetadataValue resolves a same-module BytecodeClosure (a free function passed by value through an `any` binding) to its populated function metadata before delegating.
func (vm *VM) reflectFunctionMetadataValue(value runtime.Value) (runtime.FunctionMetadata, bool) {
	if set, ok := value.(runtime.OverloadedFunction); ok && len(set.Indices) > 0 {
		if info, ok := vm.functionInfoIn(set.Module, set.Indices[0]); ok {
			fn := bytecodeFunctionFromInfo(info, set.Indices[0], set.Module, false)
			fn.Parameters = parameterMetadataFromFunctionInfo(info, int(info.UpvalueCount))
			value = fn
		}
	}

	return reflectFunctionMetadata(vm.resolveClosureFunction(value))
}

// closureIsOverloadedStatic reports whether a static method value stands for a class's overload set.
func (vm *VM) closureIsOverloadedStatic(closure runtime.BytecodeClosure) bool {
	info, ok := vm.functionInfoIn(closure.Module, closure.FunctionIndex)
	if !ok {
		return false
	}
	className, member, ok := strings.Cut(info.Name, ".")
	if !ok {
		return false
	}
	return vm.memberOverloadCount(closure.Module, className, member, true) > 1
}

// memberOverloadCount counts the distinct overloads a class's method name dispatches over, ancestors included.
func (vm *VM) memberOverloadCount(module, className, member string, static bool) int {
	return len(vm.memberOverloadKeys(module, className, member, static))
}

// ownsModule reports whether module is this VM's; "" is the entry script, which a module's VM must ask the loader for.
func (vm *VM) ownsModule(module string) bool {
	return module == vm.moduleName || module == "" && vm.moduleLoader == nil
}

func (vm *VM) memberOverloadKeys(module, className, member string, static bool) []string {
	if vm.ownsModule(module) {
		return vm.OverloadSignatures(className, member, static)
	}
	if lister, ok := vm.moduleLoader.(overloadSignatureLister); ok {
		return lister.MethodOverloadSignatures(module, className, member, static)
	}
	return nil
}

func (vm *VM) resolveClosureFunction(value runtime.Value) runtime.Value {
	closure, ok := value.(runtime.BytecodeClosure)
	if !ok {
		return value
	}
	if closure.Module == vm.moduleName {
		if closure.FunctionIndex >= 0 && int(closure.FunctionIndex) < len(vm.curMod.Chunk.Functions) {
			return closureFunctionValue(vm.curMod.Chunk.Functions[closure.FunctionIndex], closure, vm.moduleName)
		}
	} else if vm.moduleLoader != nil {
		if info, err := vm.moduleLoader.ModuleFunctionInfo(closure.Module, closure.FunctionIndex); err == nil {
			return closureFunctionValue(info, closure, closure.Module)
		}
	}
	return value
}

func (vm *VM) reflectDecoratorTargetValue(value runtime.Value) (runtime.DecoratorTarget, bool) {
	if class, ok := value.(*runtime.Class); ok && runtime.IsBuiltinErrorClassValue(class) {
		return runtime.DecoratorTarget{Target: "class", Class: &runtime.ClassMetadata{Name: class.Name}}, true
	}
	if set, ok := value.(runtime.OverloadedFunction); ok && len(set.Indices) > 0 {
		target := runtime.DecoratorTarget{Target: "function", Module: set.Module}
		for overload, index := range set.Indices {
			info, ok := vm.functionInfoIn(set.Module, index)
			if !ok {
				continue
			}
			for _, decorator := range info.Decorators {
				decorator.Overload = int64(overload)
				target.Decorators = append(target.Decorators, decorator)
			}
		}
		return target, true
	}
	return reflectDecoratorTarget(vm.resolveClosureFunction(value))
}

// closureFunctionValue describes a closure's own parameters, skipping the leading captured-variable slots.
func closureFunctionValue(info FunctionInfo, closure runtime.BytecodeClosure, module string) runtime.BytecodeFunction {
	fn := bytecodeFunctionFromInfo(info, closure.FunctionIndex, module, false)
	fn.Parameters = parameterMetadataFromFunctionInfo(info, int(info.UpvalueCount))
	return fn
}

func reflectFunctionMetadata(value runtime.Value) (runtime.FunctionMetadata, bool) {
	switch value := value.(type) {
	case runtime.DecoratorTarget:
		if value.Function != nil {
			return *value.Function, true
		}
	case runtime.BytecodeFunction:
		metadata := bytecodeFunctionMetadata(value)
		if metadata != nil {
			return *metadata, true
		}
	case runtime.Function:
		// A module-boundary bridge wrapper carries the source function's full metadata; genuine natives degrade to empty like the evaluator.
		if value.Metadata != nil {
			return *value.Metadata, true
		}
		metadata := runtime.FunctionMetadata{Name: value.Name, ReturnType: "void"}
		if value.ReturnType != nil {
			metadata.ReturnType = value.ReturnType.String()
		}
		return metadata, true
	}
	return runtime.FunctionMetadata{}, false
}

// bytecodeClassFromInfo builds a BytecodeClass value from a class index.
// Used by reflect.class when looking up a class by name or instance so
// the produced value matches the one users get from passing the class
// reference directly.
func (vm *VM) bytecodeClassFromInfo(classInfo ClassInfo, index int64) runtime.BytecodeClass {
	return BuildBytecodeClass(vm.chunk, classInfo, index, vm.moduleName)
}

// Canonical reflectable-class builder shared with the loader so a cross-module class value carries the same method/static/constructor metadata as the declaring VM's.
func BuildBytecodeClass(chunk Chunk, classInfo ClassInfo, index int64, module string) runtime.BytecodeClass {
	return runtime.BytecodeClass{
		Module:              module,
		Name:                classInfo.Name,
		Doc:                 classInfo.Doc,
		Index:               index,
		Parent:              classInfo.ParentName,
		Fields:              append([]string(nil), classInfo.FieldNames...),
		Interfaces:          append([]string(nil), classInfo.Implements...),
		Decorators:          classInfo.ReflectionDecorators(),
		MethodDecorators:    classInfo.MethodDecorators,
		StaticDecorators:    classInfo.StaticDecorators,
		MethodMetadata:      classFunctionMetadataForChunk(chunk, module, classInfo.Methods, "method", 1),
		StaticMetadata:      classFunctionMetadataForChunk(chunk, module, classInfo.StaticMethods, "staticMethod", 0),
		StaticConsts:        staticConstNames(classInfo.StaticValues),
		ConstructorMetadata: constructorFunctionMetadataForChunk(chunk, module, classInfo.ConstructorIndices),
		Destructor:          destructorMetadataForChunk(chunk, module, classInfo),
		DefLine:             classInfo.DefLine,
		DefColumn:           classInfo.DefColumn,
	}
}

func destructorMetadataForChunk(chunk Chunk, module string, classInfo ClassInfo) *runtime.FunctionMetadata {
	index := classInfo.DestructorIndex
	if index < 0 || int(index) >= len(chunk.Functions) {
		return nil
	}
	info := chunk.Functions[index]
	return &runtime.FunctionMetadata{
		Name:       "~" + classInfo.Name,
		Target:     "method",
		Doc:        info.Doc,
		Parameters: []runtime.ParameterMetadata{},
		ReturnType: info.reflectedReturnType(),
		Decorators: append([]runtime.DecoratorMetadata(nil), info.Decorators...),
		Module:     module,
		DefLine:    info.DefLine,
		DefColumn:  info.DefColumn,
	}
}

// reflectDestructor describes a class's own `func ~Name()`, bound to instance or, for a class, taking the receiver first.
func (vm *VM) reflectDestructor(target runtime.Value, name string) runtime.Value {
	var class runtime.BytecodeClass
	var instance *runtime.Instance
	switch value := target.(type) {
	case runtime.BytecodeClass:
		class = vm.canonicalClassValue(value)
	case *runtime.Instance:
		if value == nil || value.Class == nil {
			return runtime.Null{}
		}
		instance = value
		resolved, err := vm.reflectLookupNativeCall("class", []runtime.Value{value})
		bc, ok := resolved.(runtime.BytecodeClass)
		if err != nil || !ok {
			return runtime.Null{}
		}
		class = vm.canonicalClassValue(bc)
	default:
		return runtime.Null{}
	}
	if class.Destructor == nil && class.Module == vm.moduleName && class.Index >= 0 && int(class.Index) < len(vm.chunk.Classes) && vm.chunk.Classes[class.Index].Name == class.Name {
		class.Destructor = destructorMetadataForChunk(vm.chunk, vm.moduleName, vm.chunk.Classes[class.Index])
	}
	if class.Destructor == nil || !strings.EqualFold(class.Destructor.Name, name) {
		return runtime.Null{}
	}
	metadata := *class.Destructor
	module := class.Module
	if module == "" {
		module = vm.moduleName
	}
	run := func(invoker *VM, receiver *runtime.Instance) (runtime.Value, error) {
		return runtime.Null{}, invoker.settleDestructors(invoker.destroy(class.Module, class.Name, receiver, invoker.callSiteLine))
	}
	call := func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		invoker := vm.invokerOr(caller)
		if instance != nil {
			if len(args) > 0 {
				return nil, fmt.Errorf("%s.%s expects at most 0 arguments, got %d", class.Name, metadata.Name, len(args))
			}
			return run(invoker, instance)
		}
		got := "no arguments"
		if len(args) > 0 {
			got = args[0].TypeName()
			if receiver, ok := args[0].(*runtime.Instance); ok && receiver != nil && runtime.InstanceClassMatchesExact(receiver.Class, module, class.Name) {
				if len(args) > 1 {
					return nil, fmt.Errorf("%s.%s expects at most 0 arguments, got %d", class.Name, metadata.Name, len(args)-1)
				}
				return run(invoker, receiver)
			}
		}
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s.%s expects a %s instance as its first argument, got %s", class.Name, metadata.Name, class.Name, got)}
	}
	vm.noteEscape()
	callable := runtime.Function{
		Identity: runtime.NewFunctionIdentity(),
		Name:     metadata.Name,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return call(nil, nil, args)
		},
		NativeFrom: call,
	}
	decorators := append([]runtime.DecoratorMetadata{}, metadata.Decorators...)
	return runtime.DecoratorTarget{Target: "method", Module: class.Module, Decorators: decorators, Function: &metadata, Callable: callable}
}

// reflectClassMetadata rehydrates a metadata-poor BytecodeClass (one that arrived via a variable, not a direct identifier) before reading its metadata.
func (vm *VM) reflectClassMetadata(value runtime.Value) (runtime.ClassMetadata, bool) {
	switch value := value.(type) {
	case runtime.DecoratorTarget:
		if value.Class != nil {
			return *value.Class, true
		}
	case runtime.BytecodeClass:
		return bytecodeClassMetadata(vm.canonicalClassValue(value)), true
	case *runtime.Class:
		return runtimeClassMetadata(value)
	case *runtime.Instance:
		// Accept an instance and walk to its class so framework
		// code that has the instance in hand doesn't need to
		// recover the class separately.
		if value != nil && value.Class != nil {
			return runtimeClassMetadata(value.Class)
		}
	case *runtime.EnumDef:
		md := runtime.ClassMetadata{Name: value.Name, Doc: value.Doc, Module: value.Module, Methods: vm.enumMethodNames(value)}
		md.Interfaces = append(md.Interfaces, value.Implements...)
		sort.Strings(md.Interfaces)
		return md, true
	}
	return runtime.ClassMetadata{}, false
}

// enumMethodNames lists an enum's own methods with their declared spelling.
func (vm *VM) enumMethodNames(enum *runtime.EnumDef) []string {
	names := map[string]string{}
	for key, indices := range enum.MethodIndices {
		names[key] = key
		if len(indices) == 0 {
			continue
		}
		var declared string
		if enum.Module == vm.moduleName {
			if indices[0] >= 0 && int(indices[0]) < len(vm.curMod.Chunk.Functions) {
				declared = vm.curMod.Chunk.Functions[indices[0]].Name
			}
		} else if vm.moduleLoader != nil {
			if info, err := vm.moduleLoader.ModuleFunctionInfo(enum.Module, indices[0]); err == nil {
				declared = info.Name
			}
		}
		names[key] = bytecodeFunctionMetadataName(key, []runtime.FunctionMetadata{{Name: declared}})
	}
	return sortedStringMapValues(names)
}

// vmPrimitiveTypeMetadata mirrors the evaluator's primitiveTypeMetadata
// for the VM. See evaluator.go for the rationale.
func vmPrimitiveTypeMetadata(value runtime.Value) (runtime.ClassMetadata, bool) {
	switch value.(type) {
	case *runtime.List:
		return runtime.ClassMetadata{Name: "list", Methods: vmPrimitiveMethodNamesFor("list")}, true
	case runtime.Dict:
		return runtime.ClassMetadata{Name: "dict", Methods: vmPrimitiveMethodNamesFor("dict")}, true
	case runtime.Set:
		return runtime.ClassMetadata{Name: "set", Methods: vmPrimitiveMethodNamesFor("set")}, true
	case runtime.String:
		return runtime.ClassMetadata{Name: "string", Methods: vmPrimitiveMethodNamesFor("string")}, true
	case runtime.Bytes:
		return runtime.ClassMetadata{Name: "bytes", Methods: vmPrimitiveMethodNamesFor("bytes")}, true
	case runtime.Range:
		return runtime.ClassMetadata{Name: "range", Methods: vmPrimitiveMethodNamesFor("range")}, true
	}
	return runtime.ClassMetadata{}, false
}

// vmDirValue mirrors the evaluator's dirValue: the sorted method names
// callable on a value. The numeric/bool lists and the collection lists
// (via vmPrimitiveMethodNamesFor) are kept identical to the evaluator so
// dir(value) produces byte-identical output on both backends.
func (vm *VM) vmDirValue(value runtime.Value) runtime.Value {
	var names []string
	switch v := value.(type) {
	case *runtime.Module:
		seen := map[string]bool{}
		for _, name := range v.ExportNames() {
			seen[name] = true
			names = append(names, name)
		}
		for _, name := range vm.nativeFallbackDirNames(v) {
			if !seen[name] {
				names = append(names, name)
			}
		}
	case runtime.BytecodeClass:
		names = vm.dirClassNames(v)
	case *runtime.Class:
		seen := map[string]bool{}
		methods := map[string]string{}
		for class := v; class != nil; class = class.Parent {
			for _, field := range class.Fields {
				seen[field.Name] = true
			}
			addRuntimeMethodNames(methods, class.Methods, class.MethodMetadata)
			addRuntimeMethodNames(methods, class.StaticMethods, class.StaticMetadata)
			for name := range class.StaticValues {
				seen[name] = true
			}
		}
		names = mergeDirNames(seen, methods)
	case *runtime.Instance:
		seen := map[string]bool{}
		methods := map[string]string{}
		for name := range v.Fields() {
			seen[name] = true
		}
		for class := v.Class; class != nil; class = class.Parent {
			for _, field := range class.Fields {
				seen[field.Name] = true
			}
			addRuntimeMethodNames(methods, class.Methods, class.MethodMetadata)
			addDirNames(methods, vm.runtimeClassDefaultNames(class))
		}
		names = mergeDirNames(seen, methods)
	case *runtime.EnumDef:
		names = vm.dirEnumNames(v, false)
	case runtime.EnumVariant:
		if v.Enum != nil {
			names = vm.dirEnumNames(v.Enum, true)
		}
	case runtime.Dict:
		names = vmPrimitiveMethodNamesFor("dict")
	case runtime.Set:
		names = vmPrimitiveMethodNamesFor("set")
	case *runtime.List:
		names = vmPrimitiveMethodNamesFor("list")
	case runtime.String:
		names = vmPrimitiveMethodNamesFor("string")
	case runtime.Bytes:
		names = vmPrimitiveMethodNamesFor("bytes")
	case runtime.Range:
		names = vmPrimitiveMethodNamesFor("range")
	case runtime.SmallInt, runtime.Int:
		names = vmPrimitiveMethodNamesFor("int")
	case runtime.Decimal:
		names = vmPrimitiveMethodNamesFor("decimal")
	case runtime.Float:
		names = vmPrimitiveMethodNamesFor("float")
	case runtime.Bool:
		names = vmPrimitiveMethodNamesFor("bool")
	case *runtime.Generator:
		names = append([]string(nil), native.GeneratorMethods...)
	case *runtime.NDArray:
		names = append([]string(nil), native.NDArrayMethods...)
	case *runtime.HtmlNode:
		names = append([]string(nil), native.HtmlNodeMethods...)
	case *runtime.Distribution:
		names = append([]string(nil), native.DistributionMethods...)
	case *runtime.Complex:
		names = append([]string(nil), native.ComplexMethods...)
	case *runtime.DataFrame:
		names = append([]string(nil), native.DataFrameMethods...)
	case *runtime.DFSeries:
		names = append([]string(nil), native.DFSeriesMethods...)
	case *runtime.DFExpr:
		names = append([]string(nil), native.DFExprMethods...)
	case *runtime.DFGroupBy:
		names = append([]string(nil), native.DFGroupByMethods...)
	case runtime.DateTimeInstant:
		names = append([]string(nil), native.DateTimeInstantMethods...)
	case runtime.DateTimeDuration:
		names = append([]string(nil), native.DateTimeDurationMethods...)
	case runtime.DateTimeZone:
		names = append([]string(nil), native.DateTimeZoneMethods...)
	case runtime.Function, runtime.OverloadedFunction:
		names = []string{"call"}
	default:
		names = []string{}
	}
	sort.Strings(names)
	elements := make([]runtime.Value, 0, len(names))
	for _, name := range names {
		elements = append(elements, runtime.String{Value: name})
	}
	return &runtime.List{Elements: elements}
}

func vmPrimitiveMethodNamesFor(typeName string) []string {
	return append([]string(nil), native.PrimitiveMethods[typeName]...)
}

func staticConstNames(values map[string]int64) []string {
	if len(values) == 0 {
		return nil
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	return names
}

// dirClassNames gathers a class's deduped member surface up the parent chain, matching the evaluator's dir().
func (vm *VM) dirClassNames(class runtime.BytecodeClass) []string {
	seen := map[string]bool{}
	methods := map[string]string{}
	visited := map[string]bool{}
	current := vm.canonicalClassValue(class)
	for {
		key := current.Module + "." + current.Name
		if visited[key] {
			break
		}
		visited[key] = true
		for _, field := range current.Fields {
			seen[field] = true
		}
		addRuntimeMethodNames(methods, nil, current.MethodMetadata)
		addDirNames(methods, vm.adoptedDefaultMethodNames(current))
		addRuntimeMethodNames(methods, nil, current.StaticMetadata)
		for _, name := range current.StaticConsts {
			seen[name] = true
		}
		parent, ok := vm.resolveParentClassValue(current)
		if !ok {
			break
		}
		current = parent
	}
	return mergeDirNames(seen, methods)
}

// dirEnumNames lists an enum's (or a variant's) built-in members and its methods, including adopted interface defaults.
func (vm *VM) dirEnumNames(enum *runtime.EnumDef, variant bool) []string {
	seen := map[string]bool{}
	for _, name := range runtime.EnumBuiltinMemberNames(enum, variant) {
		seen[name] = true
	}
	methods := map[string]string{}
	addDirNames(methods, vm.enumMethodNames(enum))
	addDirNames(methods, vm.adoptedDefaultMethodNames(enum))
	return mergeDirNames(seen, methods)
}

// addRuntimeMethodNames records each method's declared spelling under its lowered key; the first (most derived) wins.
func addRuntimeMethodNames(into map[string]string, methods map[string][]runtime.Function, metadata map[string][]runtime.FunctionMetadata) {
	for key, overloads := range metadata {
		if _, ok := into[key]; !ok {
			into[key] = bytecodeFunctionMetadataName(key, overloads)
		}
	}
	for key, overloads := range methods {
		if _, ok := into[key]; ok {
			continue
		}
		name := key
		if len(overloads) > 0 && overloads[0].Name != "" {
			name = bytecodeFunctionMetadataName(key, []runtime.FunctionMetadata{{Name: overloads[0].Name}})
		}
		into[key] = name
	}
}

func addDirNames(into map[string]string, names []string) {
	for _, name := range names {
		key := strings.ToLower(name)
		if _, ok := into[key]; !ok {
			into[key] = name
		}
	}
}

func mergeDirNames(seen map[string]bool, methods map[string]string) []string {
	for _, name := range methods {
		seen[name] = true
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	return names
}

// canonicalClassValue rehydrates full metadata for a bare class identifier, which compiles to a name+index-only constant.
func (vm *VM) canonicalClassValue(class runtime.BytecodeClass) runtime.BytecodeClass {
	if len(class.MethodMetadata) > 0 || len(class.StaticMetadata) > 0 || len(class.Fields) > 0 || len(class.StaticConsts) > 0 {
		return class
	}
	if vm.ownsModule(class.Module) {
		if class.Index >= 0 && int(class.Index) < len(vm.chunk.Classes) && strings.EqualFold(vm.chunk.Classes[class.Index].Name, class.Name) {
			return BuildBytecodeClass(vm.chunk, vm.chunk.Classes[class.Index], class.Index, vm.moduleName)
		}
	}
	// Foreign class (including the "" entry chunk viewed from an imported VM): resolve through the loader.
	if class.Module != vm.moduleName && vm.moduleLoader != nil {
		if resolved, ok := vm.moduleLoader.ClassValueInModule(class.Module, class.Name); ok {
			if bc, ok := resolved.(runtime.BytecodeClass); ok {
				return bc
			}
		}
	}
	return class
}

// resolveParentClassValue resolves a class's parent to a full class value, hopping modules for a qualified or home-module parent.
func (vm *VM) resolveParentClassValue(class runtime.BytecodeClass) (runtime.BytecodeClass, bool) {
	if class.Parent == "" {
		return runtime.BytecodeClass{}, false
	}
	if module, parentName, ok := splitQualifiedClassName(class.Parent); ok {
		if vm.moduleLoader != nil {
			if resolved, found := vm.moduleLoader.ClassValueInModule(module, parentName); found {
				if bc, ok := resolved.(runtime.BytecodeClass); ok {
					return bc, true
				}
			}
		}
		return runtime.BytecodeClass{}, false
	}
	home := class.Module
	if vm.ownsModule(home) {
		if idx, ok := vm.classIndex[strings.ToLower(class.Parent)]; ok {
			return vm.bytecodeClassFromInfo(vm.chunk.Classes[idx], int64(idx)), true
		}
	}
	if vm.moduleLoader != nil {
		if resolved, found := vm.moduleLoader.ClassValueInModule(home, class.Parent); found {
			if bc, ok := resolved.(runtime.BytecodeClass); ok {
				return bc, true
			}
		}
		if resolved, found := vm.moduleLoader.FindClassByName(class.Parent); found {
			if bc, ok := resolved.(runtime.BytecodeClass); ok {
				return bc, true
			}
		}
	}
	return runtime.BytecodeClass{}, false
}

func runtimeClassMetadata(value *runtime.Class) (runtime.ClassMetadata, bool) {
	if value == nil {
		return runtime.ClassMetadata{}, false
	}
	methods := map[string]string{}
	for name, overloads := range value.MethodMetadata {
		methods[name] = bytecodeFunctionMetadataName(name, overloads)
	}
	staticMethods := map[string]string{}
	for name, overloads := range value.StaticMetadata {
		staticMethods[name] = bytecodeFunctionMetadataName(name, overloads)
	}
	metadata := runtime.ClassMetadata{
		Name:          value.Name,
		Doc:           value.Doc,
		Methods:       sortedStringMapValues(methods),
		StaticMethods: sortedStringMapValues(staticMethods),
	}
	if value.Parent != nil {
		metadata.Parent = value.Parent.Name
	}
	for _, field := range value.Fields {
		metadata.Fields = append(metadata.Fields, field.Name)
	}
	for _, iface := range value.Implements {
		metadata.Interfaces = append(metadata.Interfaces, iface.Name)
	}
	sort.Strings(metadata.Fields)
	sort.Strings(metadata.Interfaces)
	return metadata, len(metadata.Methods) > 0 || len(metadata.StaticMethods) > 0 || len(metadata.Fields) > 0 || metadata.Name != ""
}

func bytecodeClassMetadata(value runtime.BytecodeClass) runtime.ClassMetadata {
	methods := map[string]string{}
	for name, overloads := range value.MethodMetadata {
		methods[name] = bytecodeFunctionMetadataName(name, overloads)
	}
	staticMethods := map[string]string{}
	for name, overloads := range value.StaticMetadata {
		staticMethods[name] = bytecodeFunctionMetadataName(name, overloads)
	}
	metadata := runtime.ClassMetadata{
		Name:          value.Name,
		Doc:           value.Doc,
		Parent:        value.Parent,
		Fields:        append([]string(nil), value.Fields...),
		Methods:       sortedStringMapValues(methods),
		StaticMethods: sortedStringMapValues(staticMethods),
		Interfaces:    append([]string(nil), value.Interfaces...),
		Module:        value.Module,
		DefLine:       value.DefLine,
		DefColumn:     value.DefColumn,
	}
	sort.Strings(metadata.Fields)
	sort.Strings(metadata.Interfaces)
	return metadata
}

func bytecodeFunctionMetadataName(fallback string, overloads []runtime.FunctionMetadata) string {
	if len(overloads) > 0 && overloads[0].Name != "" {
		if _, name, ok := strings.Cut(overloads[0].Name, "."); ok {
			return name
		}
		return overloads[0].Name
	}
	return fallback
}

func sortedStringMapValues(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, values[key])
	}
	return out
}

func bytecodeStringList(values []string) *runtime.List {
	elements := make([]runtime.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, runtime.String{Value: value})
	}
	return &runtime.List{Elements: elements}
}

func bytecodeFunctionMetadata(value runtime.BytecodeFunction) *runtime.FunctionMetadata {
	returnType := value.ReturnType
	if value.DeclaredReturnType != "" {
		returnType = value.DeclaredReturnType
	}
	return &runtime.FunctionMetadata{
		Name:           value.Name,
		Target:         "function",
		Doc:            value.Doc,
		TypeParameters: append([]string(nil), value.TypeParameters...),
		Parameters:     append([]runtime.ParameterMetadata(nil), value.Parameters...),
		ReturnType:     returnType,
		Async:          value.Async,
		Variadic:       value.Variadic,
		Decorators:     append([]runtime.DecoratorMetadata(nil), value.Decorators...),
		Module:         value.Module,
		DefLine:        value.DefLine,
		DefColumn:      value.DefColumn,
	}
}

func classMethodMetadata(class runtime.BytecodeClass, key string, static bool) *runtime.FunctionMetadata {
	var methods []runtime.FunctionMetadata
	if static {
		methods = class.StaticMetadata[key]
	} else {
		methods = class.MethodMetadata[key]
	}
	if len(methods) == 0 {
		return nil
	}
	metadata := methods[0]
	if len(methods) > 1 {
		metadata.DefLine, metadata.DefColumn = 0, 0
	}
	return &metadata
}

func decoratorMetadataDict(decorator runtime.DecoratorMetadata) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	putBytecodeDict(entries, "name", runtime.String{Value: decorator.Name})
	putBytecodeDict(entries, "target", runtime.String{Value: decorator.Target})
	putBytecodeDict(entries, "position", runtime.NewInt64(decorator.Position))
	putBytecodeDict(entries, "overload", runtime.NewInt64(decorator.Overload))
	putBytecodeDict(entries, "args", &runtime.List{Elements: append([]runtime.Value(nil), decorator.Args...)})
	named := map[string]runtime.DictEntry{}
	for name, value := range decorator.NamedArgs {
		putBytecodeDict(named, name, value)
	}
	putBytecodeDict(entries, "namedArgs", runtime.DictFromEntries(named, nil))
	putBytecodeDict(entries, "line", runtime.NewInt64(decorator.Line))
	putBytecodeDict(entries, "column", runtime.NewInt64(decorator.Column))
	return runtime.DictFromEntries(entries, nil)
}

func parameterMetadataDict(parameter runtime.ParameterMetadata) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	putBytecodeDict(entries, "name", runtime.String{Value: parameter.Name})
	putBytecodeDict(entries, "type", runtime.String{Value: parameter.Type})
	putBytecodeDict(entries, "variadic", runtime.Bool{Value: parameter.Variadic})
	putBytecodeDict(entries, "hasDefault", runtime.Bool{Value: parameter.HasDefault})
	if len(parameter.Decorators) > 0 {
		decValues := make([]runtime.Value, 0, len(parameter.Decorators))
		for _, dec := range parameter.Decorators {
			decValues = append(decValues, decoratorMetadataDict(dec))
		}
		putBytecodeDict(entries, "decorators", &runtime.List{Elements: decValues})
	}
	return runtime.DictFromEntries(entries, nil)
}

func interfaceMethodMetadataDict(method runtime.FunctionMetadata) runtime.Dict {
	params := make([]runtime.Value, 0, len(method.Parameters))
	for _, parameter := range method.Parameters {
		params = append(params, parameterMetadataDict(parameter))
	}
	entries := map[string]runtime.DictEntry{}
	putBytecodeDict(entries, "name", runtime.String{Value: method.Name})
	if method.Doc == "" {
		putBytecodeDict(entries, "doc", runtime.Null{})
	} else {
		putBytecodeDict(entries, "doc", runtime.String{Value: method.Doc})
	}
	putBytecodeDict(entries, "parameters", &runtime.List{Elements: params})
	putBytecodeDict(entries, "returnType", runtime.String{Value: method.ReturnType})
	return runtime.DictFromEntries(entries, nil)
}

func bytecodeDocMetadataDict(doc string) runtime.Dict {
	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	lineValues := make([]runtime.Value, 0, len(lines))
	for _, line := range lines {
		lineValues = append(lineValues, runtime.String{Value: line})
	}
	summary := ""
	summaryIndex := -1
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			summary = strings.TrimSpace(line)
			summaryIndex = i
			break
		}
	}
	body := ""
	if summaryIndex >= 0 && summaryIndex+1 < len(lines) {
		body = strings.TrimSpace(strings.Join(lines[summaryIndex+1:], "\n"))
	}
	entries := map[string]runtime.DictEntry{}
	putBytecodeDict(entries, "text", runtime.String{Value: doc})
	putBytecodeDict(entries, "summary", runtime.String{Value: summary})
	putBytecodeDict(entries, "body", runtime.String{Value: body})
	putBytecodeDict(entries, "lines", &runtime.List{Elements: lineValues})
	return runtime.DictFromEntries(entries, nil)
}

func putBytecodeDict(entries map[string]runtime.DictEntry, key string, value runtime.Value) {
	keyValue := runtime.String{Value: key}
	entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: value}
}

func (vm *VM) constructorFunctionMetadata(indices []int64) []runtime.FunctionMetadata {
	return constructorFunctionMetadataForChunk(vm.chunk, vm.moduleName, indices)
}

func constructorFunctionMetadataForChunk(chunk Chunk, module string, indices []int64) []runtime.FunctionMetadata {
	result := make([]runtime.FunctionMetadata, 0, len(indices))
	for _, index := range indices {
		if index < 0 || int(index) >= len(chunk.Functions) {
			continue
		}
		info := chunk.Functions[index]
		result = append(result, runtime.FunctionMetadata{
			Name:       info.Name,
			Target:     "constructor",
			Doc:        info.Doc,
			Parameters: parameterMetadataFromFunctionInfo(info, 1),
			ReturnType: info.reflectedReturnType(),
			Async:      info.Async,
			Variadic:   info.Variadic,
			Decorators: append([]runtime.DecoratorMetadata(nil), info.Decorators...),
			Module:     module,
			DefLine:    info.DefLine,
			DefColumn:  info.DefColumn,
		})
	}
	return result
}

func (vm *VM) classFunctionMetadata(methods map[string][]int64, target string, paramOffset int) map[string][]runtime.FunctionMetadata {
	return classFunctionMetadataForChunk(vm.chunk, vm.moduleName, methods, target, paramOffset)
}

func classFunctionMetadataForChunk(chunk Chunk, module string, methods map[string][]int64, target string, paramOffset int) map[string][]runtime.FunctionMetadata {
	metadata := map[string][]runtime.FunctionMetadata{}
	for name, indices := range methods {
		for _, index := range indices {
			if index < 0 || int(index) >= len(chunk.Functions) {
				continue
			}
			info := chunk.Functions[index]
			metadata[name] = append(metadata[name], runtime.FunctionMetadata{
				Name:           info.Name,
				Target:         target,
				Doc:            info.Doc,
				TypeParameters: append([]string(nil), info.TypeParameters...),
				Parameters:     parameterMetadataFromFunctionInfo(info, paramOffset),
				ReturnType:     info.reflectedReturnType(),
				Async:          info.Async,
				Generator:      info.IsGenerator,
				Variadic:       info.Variadic,
				Decorators:     append([]runtime.DecoratorMetadata(nil), info.Decorators...),
				Module:         module,
				DefLine:        info.DefLine,
				DefColumn:      info.DefColumn,
			})
		}
	}
	return metadata
}

func (vm *VM) reflectConstructors(arg runtime.Value) (runtime.Value, error) {
	/* Cross-chunk class: dispatch through the moduleLoader so the
	 * index resolves against the chunk that declared the class. */
	if bc, ok := arg.(runtime.BytecodeClass); ok && bc.Module != vm.moduleName && vm.moduleLoader != nil {
		return vm.moduleLoader.ConstructorsForModuleClass(bc)
	}
	var classIndex int64 = -1
	switch value := arg.(type) {
	case runtime.BytecodeClass:
		classIndex = value.Index
	case runtime.DecoratorTarget:
		if value.Target != "class" {
			return nil, fmt.Errorf("reflect.constructors expects class or instance, got %s", arg.TypeName())
		}
		if value.Class != nil {
			if idx, ok := vm.classIndex[strings.ToLower(value.Class.Name)]; ok {
				classIndex = int64(idx)
			}
		}
	case *runtime.Class:
	default:
		return nil, fmt.Errorf("reflect.constructors expects class or instance, got %s", arg.TypeName())
	}
	if classIndex < 0 || int(classIndex) >= len(vm.chunk.Classes) {
		return &runtime.List{Elements: []runtime.Value{}}, nil
	}
	classInfo := vm.chunk.Classes[classIndex]
	overloads := make([]runtime.Value, 0, len(classInfo.ConstructorIndices))
	for _, idx := range classInfo.ConstructorIndices {
		if idx < 0 || int(idx) >= len(vm.chunk.Functions) {
			continue
		}
		info := vm.chunk.Functions[idx]
		params := parameterMetadataFromFunctionInfo(info, 1) // skip 'this'
		paramValues := make([]runtime.Value, 0, len(params))
		for _, p := range params {
			p, err := vm.resolveParameterDecorators(p, vm.moduleName)
			if err != nil {
				return nil, err
			}
			paramValues = append(paramValues, parameterMetadataDict(p))
		}
		overloads = append(overloads, &runtime.List{Elements: paramValues})
	}
	return &runtime.List{Elements: overloads}, nil
}

func parameterMetadataFromFunctionInfo(info FunctionInfo, paramOffset int) []runtime.ParameterMetadata {
	if paramOffset > len(info.ParamNames) {
		paramOffset = len(info.ParamNames)
	}
	parameters := make([]runtime.ParameterMetadata, 0, len(info.ParamNames)-paramOffset)
	for i := paramOffset; i < len(info.ParamNames); i++ {
		typ := "any"
		if i < len(info.ParamDisplayTypes) {
			typ = info.ParamDisplayTypes[i]
		} else if i < len(info.ParamTypes) && info.ParamTypes[i] != "" {
			typ = info.ParamTypes[i]
		}
		hasDefault := false
		if i < len(info.DefaultConstants) {
			hasDefault = info.DefaultConstants[i] >= 0
		}
		var decs []runtime.DecoratorMetadata
		if i < len(info.ParamDecorators) {
			decs = info.ParamDecorators[i]
		}
		parameters = append(parameters, runtime.ParameterMetadata{
			Name:       info.displayParamName(i),
			Type:       typ,
			Variadic:   info.Variadic && i == len(info.ParamNames)-1,
			HasDefault: hasDefault,
			Decorators: decs,
		})
	}
	return parameters
}

// reflectFieldsResult returns the per-field metadata list shape that
// reflect.fields produces - {name, type, nullable, hasDefault} dicts.
// Pulls type info from the chunk's class table when available, falling
// back to "any" for builtin classes or compile-time targets without
// type info.
// loaderClassValue resolves a cross-chunk instance's class to its home-chunk BytecodeClass so reflection reads full metadata from the declaring module.
func (vm *VM) loaderClassValue(module, className string) (runtime.BytecodeClass, bool) {
	if vm.moduleLoader == nil {
		return runtime.BytecodeClass{}, false
	}
	value, ok := vm.moduleLoader.ClassValueInModule(module, className)
	if !ok {
		return runtime.BytecodeClass{}, false
	}
	bc, ok := value.(runtime.BytecodeClass)
	return bc, ok
}

func (vm *VM) reflectFieldsResult(target runtime.Value, metadata runtime.ClassMetadata) (runtime.Value, error) {
	if bc, ok := target.(runtime.BytecodeClass); ok && vm.moduleLoader != nil && bc.Module != vm.moduleName {
		// Metadata-only class values have no home chunk to execute.
		if _, loaded := vm.loaderClassValue(bc.Module, bc.Name); loaded {
			return vm.moduleLoader.FieldsForModuleClass(bc)
		}
	}
	if instance, ok := target.(*runtime.Instance); ok && instance != nil && instance.Class != nil {
		// Prefer the chunk-local ClassInfo when the instance's class
		// is in this VM's classIndex - it carries full FieldTypes
		// strings. Fall back to runtime.Class.Fields (populated at
		// construction in any originating chunk) for cross-chunk
		// instances; that path loses the type-string detail but
		// retains decorators so framework reflection still works
		// across module boundaries.
		if idx, ok := vm.classIndex[strings.ToLower(instance.Class.Name)]; ok && int(idx) < len(vm.chunk.Classes) {
			target = vm.bytecodeClassFromInfo(vm.chunk.Classes[idx], int64(idx))
		} else if bc, bok := vm.loaderClassValue(instance.Class.Module, instance.Class.Name); bok {
			// Route through the class's home chunk so the field type strings match the class-value path (the runtime.Class.Fields fallback below loses them).
			return vm.moduleLoader.FieldsForModuleClass(bc)
		} else if len(instance.Class.Fields) > 0 {
			return vm.runtimeClassFieldEntries(instance.Class)
		}
	}
	if class, ok := target.(*runtime.Class); ok && class != nil && len(class.Fields) > 0 {
		return vm.runtimeClassFieldEntries(class)
	}
	// Pull type info from the chunk's class table when reachable
	// (BytecodeClass / DecoratorTarget / string-name).
	var classInfo ClassInfo
	var haveClass bool
	switch v := target.(type) {
	case runtime.BytecodeClass:
		if v.Module == vm.moduleName && v.Index >= 0 && int(v.Index) < len(vm.chunk.Classes) {
			classInfo = vm.chunk.Classes[v.Index]
			haveClass = true
		}
	case runtime.DecoratorTarget:
		if v.Class != nil {
			if idx, ok := vm.classIndex[strings.ToLower(v.Class.Name)]; ok && int(idx) < len(vm.chunk.Classes) {
				classInfo = vm.chunk.Classes[idx]
				haveClass = true
			}
		}
	case runtime.String:
		if idx, ok := vm.classIndex[strings.ToLower(v.Value)]; ok && int(idx) < len(vm.chunk.Classes) {
			classInfo = vm.chunk.Classes[idx]
			haveClass = true
		}
	}
	if haveClass {
		type fieldEntry struct {
			name string
			dict runtime.Value
		}
		entries := make([]fieldEntry, 0, len(classInfo.FieldNames))
		for i, name := range classInfo.FieldNames {
			fieldType := "any"
			nullable := false
			if i < len(classInfo.FieldTypes) && classInfo.FieldTypes[i] != "" {
				fieldType = classInfo.FieldTypes[i]
				nullable = strings.HasPrefix(fieldType, "?")
			}
			if i < len(classInfo.FieldCheckTypes) && classInfo.FieldCheckTypes[i] != "" {
				if ref, err := parser.ParseTypeRef(classInfo.FieldCheckTypes[i]); err == nil {
					nullable = runtime.DeclaresNull(ref)
				}
			}
			var doc runtime.Value = runtime.Null{}
			if i < len(classInfo.FieldDocs) && classInfo.FieldDocs[i] != "" {
				doc = runtime.String{Value: classInfo.FieldDocs[i]}
			}
			hasDefault := (i < len(classInfo.FieldDefaults) && classInfo.FieldDefaults[i] >= 0) ||
				(i < len(classInfo.FieldDefaultFuncs) && classInfo.FieldDefaultFuncs[i] >= 0)
			fieldDict := map[string]runtime.DictEntry{
				native.DictKey(runtime.String{Value: "name"}):       {Key: runtime.String{Value: "name"}, Value: runtime.String{Value: name}},
				native.DictKey(runtime.String{Value: "type"}):       {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: fieldType}},
				native.DictKey(runtime.String{Value: "nullable"}):   {Key: runtime.String{Value: "nullable"}, Value: runtime.Bool{Value: nullable}},
				native.DictKey(runtime.String{Value: "hasDefault"}): {Key: runtime.String{Value: "hasDefault"}, Value: runtime.Bool{Value: hasDefault}},
				native.DictKey(runtime.String{Value: "doc"}):        {Key: runtime.String{Value: "doc"}, Value: doc},
			}
			decValues := []runtime.Value{}
			if i < len(classInfo.FieldDecorators) {
				for _, dec := range classInfo.FieldDecorators[i] {
					resolved, err := vm.resolveDecorator(dec, vm.moduleName)
					if err != nil {
						return nil, err
					}
					decValues = append(decValues, decoratorMetadataDict(resolved))
				}
			}
			decoratorsKey := runtime.String{Value: "decorators"}
			fieldDict[native.DictKey(decoratorsKey)] = runtime.DictEntry{Key: decoratorsKey, Value: &runtime.List{Elements: decValues}}
			entries = append(entries, fieldEntry{name: name, dict: runtime.DictFromEntries(fieldDict, nil)})
		}
		extras, order, _ := vm.interfaceFields(vm.moduleName, &classInfo)
		for _, extra := range extras {
			fieldType := extra.typ
			if fieldType == "" {
				fieldType = "any"
			}
			nullable := strings.HasPrefix(fieldType, "?")
			if ref, err := parser.ParseTypeRef(extra.check); err == nil {
				nullable = runtime.DeclaresNull(ref)
			}
			entries = append(entries, fieldEntry{name: extra.name, dict: runtime.DictFromEntries(map[string]runtime.DictEntry{
				native.DictKey(runtime.String{Value: "name"}):       {Key: runtime.String{Value: "name"}, Value: runtime.String{Value: extra.name}},
				native.DictKey(runtime.String{Value: "type"}):       {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: fieldType}},
				native.DictKey(runtime.String{Value: "nullable"}):   {Key: runtime.String{Value: "nullable"}, Value: runtime.Bool{Value: nullable}},
				native.DictKey(runtime.String{Value: "hasDefault"}): {Key: runtime.String{Value: "hasDefault"}, Value: runtime.Bool{Value: false}},
				native.DictKey(runtime.String{Value: "doc"}):        {Key: runtime.String{Value: "doc"}, Value: runtime.Null{}},
				native.DictKey(runtime.String{Value: "decorators"}): {Key: runtime.String{Value: "decorators"}, Value: &runtime.List{}},
			}, nil)})
		}
		for i, entry := range entries {
			if rank, found := order[strings.ToLower(entry.name)]; found {
				i = int(classInfo.OwnFieldCount) + rank
			}
			putBytecodeDict(entry.dict.(runtime.Dict).Entries, "position", runtime.SmallInt{Value: int64(i)})
		}
		// Sort alphabetically by name to match the evaluator's ordering.
		sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
		out := make([]runtime.Value, 0, len(entries))
		for _, e := range entries {
			out = append(out, e.dict)
		}
		return &runtime.List{Elements: out}, nil
	}
	// Last resort: name-only entries with type="any".
	entries := make([]runtime.Value, 0, len(metadata.Fields))
	for _, name := range metadata.Fields {
		entries = append(entries, runtime.DictFromEntries(map[string]runtime.DictEntry{
			native.DictKey(runtime.String{Value: "name"}):       {Key: runtime.String{Value: "name"}, Value: runtime.String{Value: name}},
			native.DictKey(runtime.String{Value: "type"}):       {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: "any"}},
			native.DictKey(runtime.String{Value: "nullable"}):   {Key: runtime.String{Value: "nullable"}, Value: runtime.Bool{Value: false}},
			native.DictKey(runtime.String{Value: "hasDefault"}): {Key: runtime.String{Value: "hasDefault"}, Value: runtime.Bool{Value: false}},
		}, nil))
	}
	return &runtime.List{Elements: entries}, nil
}

type moduleFromImportsSource interface {
	FromImportsFor(module string) map[string]string
}

// putTypeClasses adds the classes typ names, resolved where the member is declared.
func (vm *VM) putTypeClasses(entries map[string]runtime.DictEntry, typ, module string) {
	className, elementName := runtime.ParameterClassNames(typ)
	putBytecodeDict(entries, "class", vm.resolveScopedClass(className, module))
	putBytecodeDict(entries, "elementClass", vm.resolveScopedClass(elementName, module))
	putBytecodeDict(entries, "valueClass", vm.resolveScopedClass(runtime.DictValueClassName(typ), module))
	if names := runtime.TypeArgumentClassNames(typ); names != nil {
		arguments := make([]runtime.Value, len(names))
		for i, name := range names {
			arguments[i] = vm.resolveScopedClass(name, module)
		}
		putBytecodeDict(entries, "typeArguments", &runtime.List{Elements: arguments})
	}
}

func (vm *VM) resolveScopedClass(name, module string) runtime.Value {
	if name == "" {
		return runtime.Null{}
	}
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix := name[:dot]
		if canonical, ok := vm.importScopeFor(module).moduleAliases[prefix]; ok {
			prefix = canonical
		}
		if class, ok := vm.classValueInModule(prefix, name[dot+1:]); ok {
			return class
		}
		if members, ok := vm.statefulNative.(nativeMemberValuer); ok {
			if class, found := members.NativeMemberValue(prefix, name[dot+1:]); found {
				if _, isClass := class.(*runtime.Class); isClass {
					return class
				}
			}
		}
		return runtime.Null{}
	}
	if class, ok := vm.classValueInModule(module, name); ok {
		return class
	}
	if target, ok := vm.importScopeFor(module).fromImports[name]; ok {
		if dot := strings.LastIndexByte(target, '.'); dot > 0 {
			if class, ok := vm.classValueInModule(target[:dot], target[dot+1:]); ok {
				return class
			}
		}
	}
	return runtime.Null{}
}

// writtenTypeName spells a name as module's source writes it, where an import wins over a module path of the same name.
func (vm *VM) writtenTypeName(name, module string) string {
	hidden := vm.chunk.HiddenAliases
	if module != vm.moduleName {
		if vm.moduleLoader == nil {
			return name
		}
		loaded, ok := vm.moduleLoader.ModuleChunk(module)
		if !ok || loaded == nil {
			return name
		}
		hidden = loaded.HiddenAliases
	}
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		if canonical, ok := hidden[name[:dot]]; ok {
			return canonical + name[dot:]
		}
	}
	return name
}

func (vm *VM) resolveScopedEnum(name, module string) runtime.Value {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix, member := name[:dot], name[dot+1:]
		if canonical, ok := vm.importScopeFor(module).moduleAliases[prefix]; ok {
			prefix = canonical
		}
		if enum, ok := vm.enumInModule(prefix, member); ok {
			return enum
		}
		if members, ok := vm.statefulNative.(nativeMemberValuer); ok {
			if value, found := members.NativeMemberValue(prefix, member); found {
				if enum, isEnum := value.(*runtime.EnumDef); isEnum {
					return enum
				}
			}
		}
		return runtime.Null{}
	}
	if enum, ok := vm.enumInModule(module, name); ok {
		return enum
	}
	if target, ok := vm.importScopeFor(module).fromImports[name]; ok {
		if dot := strings.LastIndexByte(target, '.'); dot > 0 {
			if enum, ok := vm.enumInModule(target[:dot], target[dot+1:]); ok {
				return enum
			}
		}
	}
	return runtime.Null{}
}

// enumInModule finds an enum declared in module, exported or not, once its declaration has run.
func (vm *VM) enumInModule(module, name string) (*runtime.EnumDef, bool) {
	var constants []runtime.Value
	if module == vm.moduleName {
		constants = vm.chunk.Constants
	} else if vm.moduleLoader != nil {
		chunk, ok := vm.moduleLoader.ModuleChunk(module)
		if !ok || chunk == nil {
			return nil, false
		}
		constants = chunk.Constants
	}
	for _, constant := range constants {
		if enum, ok := constant.(*runtime.EnumDef); ok && enum.Name == name && enum.InterfacesBound() {
			return enum, true
		}
	}
	return nil, false
}

type importScope struct {
	moduleAliases map[string]string
	fromImports   map[string]string
}

func (vm *VM) importScopeFor(module string) importScope {
	if module == vm.moduleName {
		return importScope{moduleAliases: vm.chunk.ModuleAliases, fromImports: vm.chunk.FromImports}
	}
	var scope importScope
	if source, ok := vm.moduleLoader.(moduleAliasSource); ok {
		scope.moduleAliases = source.ModuleAliasesFor(module)
	}
	if source, ok := vm.moduleLoader.(moduleFromImportsSource); ok {
		scope.fromImports = source.FromImportsFor(module)
	}
	return scope
}

// classDeclarationRan reports whether a class of the running module has been declared yet, as a plain reference requires.
func (vm *VM) classDeclarationRan(class runtime.BytecodeClass) bool {
	if class.Module != vm.moduleName {
		return true
	}
	index, ok := vm.classIndex[strings.ToLower(class.Name)]
	if !ok {
		return true
	}
	return vm.classDeclaredError(int64(index)) == nil
}

// reflectClassInfo finds a user class value's declaration in its home chunk.
func (vm *VM) reflectClassInfo(value runtime.Value) (*ClassInfo, bool) {
	switch value.(type) {
	case runtime.BytecodeClass, runtime.DecoratorTarget, *runtime.Instance:
	default:
		return nil, false
	}
	class, ok := vm.concreteClassValue(value)
	if !ok {
		return nil, false
	}
	if class.Module == vm.moduleName {
		if index, found := vm.classIndex[strings.ToLower(class.Name)]; found && vm.chunk.Classes[index].Name == class.Name {
			return &vm.chunk.Classes[index], true
		}
		return nil, false
	}
	info, _, found := vm.foreignClassInfo(class.Module, class.Name)
	return info, found
}

func (vm *VM) classValueInModule(module, name string) (runtime.Value, bool) {
	if module == vm.moduleName {
		if index, ok := vm.classIndex[strings.ToLower(name)]; ok && vm.chunk.Classes[index].Name == name {
			return vm.bytecodeClassFromInfo(vm.chunk.Classes[index], int64(index)), true
		}
	}
	if vm.moduleLoader == nil {
		return nil, false
	}
	found, ok := vm.moduleLoader.ClassValueInModule(module, name)
	if !ok {
		return nil, false
	}
	if class, isClass := found.(runtime.BytecodeClass); !isClass || class.Name != name {
		return nil, false
	}
	return found, true
}

func (vm *VM) reflectInheritedFields(target runtime.Value) (runtime.Value, error) {
	class, ok := vm.concreteClassValue(target)
	if !ok {
		return vm.reflectNativeCall("fields", []runtime.Value{target})
	}
	seen := map[string]bool{}
	out := []runtime.Value{}
	for depth := 0; depth < 256; depth++ {
		own, err := vm.reflectNativeCall("fields", []runtime.Value{class})
		if err != nil {
			return nil, err
		}
		if list, isList := own.(*runtime.List); isList {
			for _, entry := range list.Elements {
				dict, isDict := entry.(runtime.Dict)
				if !isDict {
					continue
				}
				name, _ := dict.EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String)
				if seen[name.Value] {
					continue
				}
				seen[name.Value] = true
				tagged := runtime.DictFromEntries(make(map[string]runtime.DictEntry, len(dict.Entries)+1), nil)
				for k, v := range dict.Entries {
					tagged.Entries[k] = v
				}
				putBytecodeDict(tagged.Entries, "declaringClass", class)
				out = append(out, tagged)
			}
		}
		if class.Parent == "" {
			break
		}
		parent, found := vm.resolveScopedClass(class.Parent, class.Module).(runtime.BytecodeClass)
		if !found {
			break
		}
		class = parent
	}
	return &runtime.List{Elements: out}, nil
}

func (vm *VM) concreteClassValue(value runtime.Value) (runtime.BytecodeClass, bool) {
	resolved, err := vm.reflectNativeCall("class", []runtime.Value{value})
	if err != nil {
		return runtime.BytecodeClass{}, false
	}
	switch v := resolved.(type) {
	case runtime.BytecodeClass:
		// Some class values carry no parent metadata; the declaring chunk has it.
		if v.Parent == "" {
			if full, ok := vm.classValueInModule(v.Module, v.Name); ok {
				if class, isClass := full.(runtime.BytecodeClass); isClass {
					return class, true
				}
			}
		}
		return v, true
	case runtime.DecoratorTarget:
		if v.Target == "class" && v.Class != nil {
			if found, ok := vm.classValueInModule(vm.moduleName, v.Class.Name); ok {
				class, isClass := found.(runtime.BytecodeClass)
				return class, isClass
			}
		}
	}
	return runtime.BytecodeClass{}, false
}

func (vm *VM) withFieldClasses(result runtime.Value, target runtime.Value) runtime.Value {
	list, ok := result.(*runtime.List)
	if !ok {
		return result
	}
	class, haveClass := vm.concreteClassValue(target)
	out := make([]runtime.Value, 0, len(list.Elements))
	for _, entry := range list.Elements {
		dict, isDict := entry.(runtime.Dict)
		if !isDict {
			out = append(out, entry)
			continue
		}
		tagged := runtime.DictFromEntries(make(map[string]runtime.DictEntry, len(dict.Entries)+3), nil)
		for k, v := range dict.Entries {
			tagged.Entries[k] = v
		}
		typ, _ := dict.EntryValue(native.DictKey(runtime.String{Value: "type"})).(runtime.String)
		if haveClass {
			name, _ := dict.EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String)
			typ.Value = vm.resolvedFieldType(class, name.Value, typ.Value)
		} else {
			typ.Value = ""
		}
		vm.putTypeClasses(tagged.Entries, typ.Value, class.Module)
		out = append(out, tagged)
	}
	return &runtime.List{Elements: out}
}

func (vm *VM) withOverloadParameterClasses(result runtime.Value, module string) runtime.Value {
	overloads, ok := result.(*runtime.List)
	if !ok {
		return result
	}
	out := make([]runtime.Value, 0, len(overloads.Elements))
	for _, overload := range overloads.Elements {
		params, isList := overload.(*runtime.List)
		if !isList {
			out = append(out, overload)
			continue
		}
		resolved := make([]runtime.Value, 0, len(params.Elements))
		for _, param := range params.Elements {
			dict, isDict := param.(runtime.Dict)
			if !isDict {
				resolved = append(resolved, param)
				continue
			}
			tagged := runtime.DictFromEntries(make(map[string]runtime.DictEntry, len(dict.Entries)+2), nil)
			for k, v := range dict.Entries {
				tagged.Entries[k] = v
			}
			typ, _ := dict.EntryValue(native.DictKey(runtime.String{Value: "type"})).(runtime.String)
			vm.putTypeClasses(tagged.Entries, typ.Value, module)
			resolved = append(resolved, tagged)
		}
		out = append(out, &runtime.List{Elements: resolved})
	}
	return &runtime.List{Elements: out}
}

func (vm *VM) classFieldsForConversion(classValue runtime.Value) ([]native.ClassFieldInfo, error) {
	var typeArgs []string
	if bound, isBound := classValue.(runtime.BoundClass); isBound {
		classValue, typeArgs = bound.Class, bound.TypeArgs
	}
	class, ok := vm.concreteClassValue(classValue)
	if !ok {
		return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
	}
	key := class.Module + "." + class.Name + "<" + strings.Join(typeArgs, ",")
	if cached, hit := vm.classFieldsCache[key]; hit {
		return cached, nil
	}
	listed, err := vm.reflectInheritedFields(class)
	if err != nil {
		return nil, err
	}
	var out []native.ClassFieldInfo
	if list, isList := listed.(*runtime.List); isList {
		for _, entry := range list.Elements {
			dict, isDict := entry.(runtime.Dict)
			if !isDict {
				continue
			}
			name, _ := dict.EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String)
			typ, _ := dict.EntryValue(native.DictKey(runtime.String{Value: "type"})).(runtime.String)
			declaring := nonNullValue(dict.EntryValue(native.DictKey(runtime.String{Value: "declaringClass"})))
			if owner, isClass := declaring.(runtime.BytecodeClass); isClass {
				typ.Value = vm.resolvedFieldType(owner, name.Value, typ.Value)
				field := native.ClassFieldInfo{Name: name.Value, Type: typ.Value, Declaring: declaring}
				out = append(out, native.BindFieldTypes([]native.ClassFieldInfo{field}, vm.declaringBindings(class, owner, typeArgs), parsedBindingRef)...)
				continue
			}
			out = append(out, native.ClassFieldInfo{Name: name.Value, Type: typ.Value, Declaring: declaring})
		}
	}
	if vm.classFieldsCache == nil {
		vm.classFieldsCache = map[string][]native.ClassFieldInfo{}
	}
	vm.classFieldsCache[key] = out
	return out, nil
}

// declaringBindings is what the type parameters of owner, class or one of its ancestors, stand for in class<typeArgs>.
func (vm *VM) declaringBindings(class, owner runtime.BytecodeClass, typeArgs []string) map[string]string {
	if len(vm.classTypeParameters(owner)) == 0 {
		return nil
	}
	bindings := classTypeBindings(vm.classTypeParameters(class), typeArgs)
	if owner.Module == class.Module && owner.Name == class.Name {
		return bindings
	}
	target, ok := vm.runtimeClassByIdentity(class.Module, class.Name)
	if !ok {
		return bindings
	}
	return runtime.AncestorBindings(target, runtime.DeclaringAncestor(target, owner.Module, owner.Name), bindings)
}

// classTypeParameters reads a class's type parameters from its declaring chunk, which may belong to another module.
func (vm *VM) classTypeParameters(class runtime.BytecodeClass) []string {
	if info := vm.declaredClassInfo(class); info != nil {
		return info.TypeParameters
	}
	return nil
}

func (vm *VM) declaredClassInfo(class runtime.BytecodeClass) *ClassInfo {
	chunk := &vm.chunk
	if class.Module != vm.moduleName {
		if vm.moduleLoader == nil {
			return nil
		}
		foreign, ok := vm.moduleLoader.ModuleChunk(class.Module)
		if !ok {
			return nil
		}
		chunk = foreign
	}
	if class.Index < 0 || int(class.Index) >= len(chunk.Classes) || chunk.Classes[class.Index].Name != class.Name {
		return nil
	}
	return &chunk.Classes[class.Index]
}

type conversionType struct {
	class runtime.Value
	enum  *runtime.EnumDef
}

// resolveConversionType resolves a field type name in its declaring class's module, memoised per class since chunks are immutable once loaded.
func (vm *VM) resolveConversionType(declaring runtime.Value, name string) (runtime.Value, *runtime.EnumDef) {
	class, scoped := declaring.(runtime.BytecodeClass)
	key := "\x00" + name
	if scoped {
		key = class.Module + "\x00" + class.Name + key
	}
	if found, hit := vm.conversionTypes[key]; hit {
		return found.class, found.enum
	}
	found, enum := vm.lookupConversionType(declaring, name)
	if vm.conversionTypes == nil {
		vm.conversionTypes = map[string]conversionType{}
	}
	vm.conversionTypes[key] = conversionType{class: found, enum: enum}
	return found, enum
}

// lookupConversionType falls back to any loaded class of the simple name for type arguments bound in another module.
func (vm *VM) lookupConversionType(declaring runtime.Value, name string) (runtime.Value, *runtime.EnumDef) {
	base, args := native.SplitGenericTypeName(name)
	var found runtime.Value
	class, scoped := declaring.(runtime.BytecodeClass)
	bare, entry := runtime.CutEntryTypeName(base)
	if entry {
		base, class, scoped = bare, runtime.BytecodeClass{}, true
	}
	if scoped {
		found = nonNullValue(vm.resolveScopedClass(base, class.Module))
		if found == nil && len(args) == 0 {
			if enum := vm.rowMapEnum(base, class); enum != nil {
				return nil, enum
			}
		}
	}
	if found == nil {
		found, _ = vm.resolveDeserializeClass(native.SimpleTypeName(base))
	}
	if found == nil || len(args) == 0 {
		return found, nil
	}
	if scoped {
		for i, arg := range args {
			args[i] = native.QualifyTypeNames(arg, func(name string) string {
				if bare, entry := runtime.CutEntryTypeName(name); entry {
					return runtime.QualifiedTypeName("", bare)
				}
				return vm.bindingTypeName(name, class)
			})
		}
	}
	return runtime.BoundClass{Class: found, TypeArgs: args}, nil
}

// bindingTypeName spells a type name as a type argument written in the declaring class's module binds it: alias qualifiers become canonical modules and module-level names gain their module.
func (vm *VM) bindingTypeName(name string, declaring runtime.BytecodeClass) string {
	if strings.Contains(name, ".") {
		return vm.canonicalTypeQualifiers(name, declaring.Module)
	}
	if class, ok := nonNullValue(vm.resolveScopedClass(name, declaring.Module)).(runtime.BytecodeClass); ok {
		return runtime.QualifiedTypeName(class.Module, name)
	}
	if enum := vm.rowMapEnum(name, declaring); enum != nil {
		return runtime.QualifiedTypeName(enum.Module, name)
	}
	return name
}

func nonNullValue(v runtime.Value) runtime.Value {
	if v == nil {
		return nil
	}
	if _, isNull := v.(runtime.Null); isNull {
		return nil
	}
	return v
}

func (vm *VM) reflectOwnFields(target runtime.Value) (runtime.Value, error) {
	metadata, ok := vm.reflectClassMetadata(target)
	if !ok {
		metadata, ok = vmPrimitiveTypeMetadata(target)
	}
	if !ok {
		return nil, fmt.Errorf("reflect.fields expects class, got %s", target.TypeName())
	}
	fields, err := vm.reflectFieldsResult(target, metadata)
	if err != nil {
		return nil, err
	}
	return vm.withFieldClasses(fields, target), nil
}

func reflectFieldsCacheKey(target runtime.Value, inherited bool, module string) (string, bool) {
	suffix := "|own"
	if inherited {
		suffix = "|inherited"
	}
	switch v := target.(type) {
	case runtime.BytecodeClass:
		return "c:" + v.Module + "." + v.Name + suffix, true
	case *runtime.Instance:
		if v != nil && v.Class != nil {
			return "i:" + v.Class.Module + "." + v.Class.Name + suffix, true
		}
	case runtime.DecoratorTarget:
		if v.Target == "class" && v.Class != nil {
			return "t:" + module + "." + v.Class.Name + suffix, true
		}
	}
	return "", false
}

// cachedReflectFields memoises reflect.fields per class (chunks are immutable once loaded) and hands each caller fresh dicts.
func (vm *VM) cachedReflectFields(target runtime.Value, inherited bool) (runtime.Value, error) {
	key, cacheable := reflectFieldsCacheKey(target, inherited, vm.moduleName)
	if cacheable {
		if cached, ok := vm.reflectFieldsCache[key]; ok {
			return copyFieldEntries(cached), nil
		}
	}
	var result runtime.Value
	var err error
	if inherited {
		result, err = vm.reflectInheritedFields(target)
	} else {
		result, err = vm.reflectOwnFields(target)
	}
	if err != nil || !cacheable {
		return result, err
	}
	list, ok := result.(*runtime.List)
	if !ok {
		return result, nil
	}
	if vm.reflectFieldsCache == nil {
		vm.reflectFieldsCache = map[string]*runtime.List{}
	}
	vm.reflectFieldsCache[key] = copyFieldEntries(list).(*runtime.List)
	return result, nil
}

func copyFieldEntries(value runtime.Value) runtime.Value {
	list, ok := value.(*runtime.List)
	if !ok {
		return value
	}
	out := make([]runtime.Value, len(list.Elements))
	for i, element := range list.Elements {
		out[i] = copyMetadataValue(element)
	}
	return &runtime.List{Elements: out}
}

// copyMetadataValue copies the dict and list containers of reflection metadata; leaf values (strings, classes) are shared.
func copyMetadataValue(value runtime.Value) runtime.Value {
	switch v := value.(type) {
	case runtime.Dict:
		entries := make(map[string]runtime.DictEntry, v.Len())
		v.ForEachEntry(func(k string, entry runtime.DictEntry) bool {
			entries[k] = runtime.DictEntry{Key: entry.Key, Value: copyMetadataValue(entry.Value)}
			return true
		})
		return runtime.DictFromEntries(entries, nil)
	case *runtime.List:
		elements := make([]runtime.Value, len(v.Elements))
		for i, element := range v.Elements {
			elements[i] = copyMetadataValue(element)
		}
		return &runtime.List{Elements: elements}
	}
	return value
}

// runtimeClassFieldEntries renders reflect.fields for a class known only as a runtime.Class (built-in or cross-chunk).
func (vm *VM) runtimeClassFieldEntries(class *runtime.Class) (runtime.Value, error) {
	entries := make([]runtime.Value, 0, len(class.Fields))
	for position, field := range class.Fields {
		fieldType := "any"
		nullable := false
		if field.Type != nil {
			fieldType = field.Type.String()
			nullable = field.Type.Nullable
		}
		if field.CheckType != nil {
			nullable = runtime.DeclaresNull(field.CheckType)
		} else if field.TypeName != "" {
			if ref, err := parser.ParseTypeRef(field.TypeName); err == nil {
				nullable = nullable || runtime.DeclaresNull(ref)
			}
		}
		var doc runtime.Value = runtime.Null{}
		if field.Doc != "" {
			doc = runtime.String{Value: field.Doc}
		}
		decValues := make([]runtime.Value, 0, len(field.DecoratorMeta))
		for _, dec := range field.DecoratorMeta {
			resolved, err := vm.resolveDecorator(dec, class.Module)
			if err != nil {
				return nil, err
			}
			decValues = append(decValues, decoratorMetadataDict(resolved))
		}
		entries = append(entries, runtime.DictFromEntries(map[string]runtime.DictEntry{
			native.DictKey(runtime.String{Value: "name"}):       {Key: runtime.String{Value: "name"}, Value: runtime.String{Value: field.Name}},
			native.DictKey(runtime.String{Value: "type"}):       {Key: runtime.String{Value: "type"}, Value: runtime.String{Value: fieldType}},
			native.DictKey(runtime.String{Value: "nullable"}):   {Key: runtime.String{Value: "nullable"}, Value: runtime.Bool{Value: nullable}},
			native.DictKey(runtime.String{Value: "hasDefault"}): {Key: runtime.String{Value: "hasDefault"}, Value: runtime.Bool{Value: field.Default != nil}},
			native.DictKey(runtime.String{Value: "position"}):   {Key: runtime.String{Value: "position"}, Value: runtime.SmallInt{Value: int64(position)}},
			native.DictKey(runtime.String{Value: "doc"}):        {Key: runtime.String{Value: "doc"}, Value: doc},
			native.DictKey(runtime.String{Value: "decorators"}): {Key: runtime.String{Value: "decorators"}, Value: &runtime.List{Elements: decValues}},
		}, nil))
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a := entries[i].(runtime.Dict).EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String).Value
		b := entries[j].(runtime.Dict).EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String).Value
		return a < b
	})
	return &runtime.List{Elements: entries}, nil
}

func reflectIsBuiltinValue(value runtime.Value) (runtime.Value, error) {
	switch class := value.(type) {
	case *runtime.Class:
		return runtime.Bool{Value: runtime.IsBuiltinClass(class)}, nil
	case runtime.BytecodeClass:
		return runtime.Bool{Value: false}, nil
	case runtime.DecoratorTarget:
		if class.Target == "class" {
			return runtime.Bool{Value: false}, nil
		}
	}
	return nil, fmt.Errorf("reflect.isBuiltin expects class, got %s", value.TypeName())
}

// firstOverloadDecorators keeps the decorators of the first overload, the one reflect.parameters describes.
func firstOverloadDecorators(decorators []runtime.DecoratorMetadata) []runtime.DecoratorMetadata {
	first := []runtime.DecoratorMetadata{}
	for _, decorator := range decorators {
		if decorator.Overload == 0 {
			first = append(first, decorator)
		}
	}
	return first
}

// moduleLabel names a module value for diagnostics; a native module value carries only its canonical name.
func (vm *VM) shadowNote(canonical string) string {
	return modules.NewResolver(vm.modulePaths).ShadowNote(canonical)
}

func moduleLabel(module *runtime.Module) string {
	if module.Name != "" {
		return module.Name
	}
	return module.Canonical
}
