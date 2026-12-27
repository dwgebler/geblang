package evaluator

import (
	"errors"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/bytecode"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"sort"
	"strconv"
	"strings"
)

func (e *Evaluator) evalReflectClassesCall(call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	args, err := e.evalCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	if len(args) != 0 {
		return nil, fmt.Errorf("reflect.classes takes no arguments")
	}
	return &runtime.List{Elements: e.reflectClassList()}, nil
}

// reflectClassList orders classes as the VM does: entry module, then modules in the order they started loading, each in declaration order.
func (e *Evaluator) reflectClassList() []runtime.Value {
	rank := map[string]int{"": 0}
	var classes []*runtime.Class
	for cur := e; cur != nil; cur = cur.parent {
		for _, m := range cur.moduleLoadOrder {
			if _, ok := rank[m]; !ok {
				rank[m] = len(rank)
			}
		}
		classes = append(classes, cur.classOrder...)
	}
	unloaded := len(rank)
	position := func(c *runtime.Class) int {
		if r, ok := rank[c.DefinitionModule]; ok {
			return r
		}
		return unloaded
	}
	seen := map[string]bool{}
	ordered := make([]*runtime.Class, 0, len(classes))
	for _, c := range classes {
		key := c.DefinitionModule + "." + c.Name
		if !seen[key] {
			seen[key] = true
			ordered = append(ordered, c)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return position(ordered[i]) < position(ordered[j]) })
	out := make([]runtime.Value, 0, len(ordered))
	for _, c := range ordered {
		out = append(out, c)
	}
	return out
}

func (e *Evaluator) evalReflectLookupCall(call *ast.CallExpression, env *runtime.Environment, name string) (runtime.Value, error) {
	args, err := e.evalCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	return e.reflectLookup(args, env, name)
}

// reflectLookupBuiltin serves reflect lookups used as function values, which have no call-site scope, from the entry scope.
func (e *Evaluator) reflectLookupBuiltin(name string) builtinFunc {
	return func(_ *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
		env := runtime.NewEnvironment()
		for cur := e; cur != nil; cur = cur.parent {
			if cur.entryEnv != nil {
				env = cur.entryEnv
				break
			}
		}
		return e.reflectLookup(args, env, name)
	}
}

func (e *Evaluator) reflectClassesBuiltin(_ *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("reflect.classes takes no arguments")
	}
	return &runtime.List{Elements: e.reflectClassList()}, nil
}

func (e *Evaluator) reflectLookup(args []runtime.Value, env *runtime.Environment, name string) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.%s expects exactly one argument", name)
	}
	// `reflect.class` / `reflect.function` / `reflect.module` accept either
	// a name string (legacy) or a value of the appropriate kind. Passing
	// the value itself lets framework code work uniformly with the VM
	// backend, which has always accepted values directly.
	if name == "class" {
		switch v := args[0].(type) {
		case *runtime.Class:
			return v, nil
		case *runtime.Instance:
			if v != nil && v.Class != nil {
				return v.Class, nil
			}
			return runtime.Null{}, nil
		case runtime.Error:
			if class := runtime.ErrorClassOf(v); class != nil {
				return class, nil
			}
		}
	}
	if name == "function" {
		switch v := args[0].(type) {
		case runtime.Function, runtime.OverloadedFunction:
			return v, nil
		}
	}
	if name == "module" {
		if mod, ok := args[0].(*runtime.Module); ok {
			return mod, nil
		}
	}
	if iface, ok := args[0].(*runtime.Interface); ok && name == "interface" {
		return iface, nil
	}
	targetName, ok := args[0].(runtime.String)
	if !ok {
		if name == "class" {
			return nil, fmt.Errorf("reflect.class expects class, instance, or name string, got %s", args[0].TypeName())
		}
		if name == "interface" {
			return nil, fmt.Errorf("reflect.interface expects interface or name string, got %s", args[0].TypeName())
		}
		if name == "function" {
			return nil, fmt.Errorf("reflect.function expects function, got %s", args[0].TypeName())
		}
		return nil, fmt.Errorf("reflect.%s argument must be a %s value or name string", name, name)
	}
	value, ok, err := e.reflectLookupValue(targetName.Value, env)
	if err != nil {
		return nil, err
	}
	if !ok && name == "class" {
		// Fall back to the cross-module class registry so framework
		// code can resolve a class by name even when the local env
		// doesn't have it (the user's classes live in their own
		// module's env, but a framework helper imported into the
		// user's program still needs to reflect on them).
		if class, found := e.bareClass(targetName.Value); found {
			return class, nil
		}
		if dot := strings.LastIndexByte(targetName.Value, '.'); dot > 0 {
			if _, bound := env.Get(targetName.Value[:dot]); !bound {
				if class, found := e.classInModule(targetName.Value[:dot], targetName.Value[dot+1:]); found {
					return class, nil
				}
			}
		}
	}
	if !ok && name == "interface" {
		if iface, found := e.bareInterface(targetName.Value); found {
			return iface, nil
		}
		if dot := strings.LastIndexByte(targetName.Value, '.'); dot > 0 {
			if _, bound := env.Get(targetName.Value[:dot]); !bound {
				if iface, found := e.interfaceInModule(targetName.Value[:dot], targetName.Value[dot+1:]); found {
					return iface, nil
				}
			}
		}
	}
	if !ok && name == "function" {
		if function, found := e.bareExportedFunction(targetName.Value); found {
			return function, nil
		}
		if value, found := e.nativeQualifiedFunctionValue(targetName.Value, env); found {
			return value, nil
		}
	}
	if !ok {
		return runtime.Null{}, nil
	}
	switch name {
	case "function":
		switch value := value.(type) {
		case runtime.Function, runtime.OverloadedFunction:
			return value, nil
		default:
			return nil, fmt.Errorf("reflect.function %q is %s, not function", targetName.Value, value.TypeName())
		}
	case "class":
		class, ok := value.(*runtime.Class)
		if !ok {
			return nil, fmt.Errorf("reflect.class %q is %s, not class", targetName.Value, value.TypeName())
		}
		return class, nil
	case "interface":
		iface, ok := value.(*runtime.Interface)
		if !ok {
			return nil, fmt.Errorf("reflect.interface %q is %s, not interface", targetName.Value, value.TypeName())
		}
		return iface, nil
	case "module":
		module, ok := value.(*runtime.Module)
		if !ok {
			return nil, fmt.Errorf("reflect.module %q is %s, not module", targetName.Value, value.TypeName())
		}
		return module, nil
	default:
		return nil, fmt.Errorf("unsupported reflect lookup %s", name)
	}
}

// nativeQualifiedFunctionValue resolves "module.fn" to a native module function value, for reflect.function name lookups.
func (e *Evaluator) nativeQualifiedFunctionValue(name string, env *runtime.Environment) (runtime.Value, bool) {
	moduleName, exportName, ok := strings.Cut(name, ".")
	if !ok {
		return nil, false
	}
	moduleValue, found := env.Get(moduleName)
	if !found {
		return nil, false
	}
	module, ok := moduleValue.(*runtime.Module)
	if !ok {
		return nil, false
	}
	canonical := module.Canonical
	if canonical == "" {
		canonical = module.Name
	}
	value, found := e.NativeMemberValue(canonical, exportName)
	if _, isFn := value.(runtime.Function); !found || !isFn {
		return nil, false
	}
	return value, true
}

func (e *Evaluator) reflectLookupValue(name string, env *runtime.Environment) (runtime.Value, bool, error) {
	if moduleName, exportName, ok := strings.Cut(name, "."); ok {
		moduleValue, valueOK := env.Get(moduleName)
		if !valueOK {
			if class, builtin := runtime.BuiltinErrorClass(moduleName); builtin {
				moduleValue, valueOK = class, true
			}
		}
		if !valueOK {
			return nil, false, nil
		}
		module, ok := moduleValue.(*runtime.Module)
		if !ok {
			return nil, false, fmt.Errorf("reflect lookup %q: %s is not a module", name, moduleName)
		}
		value, ok := module.Export(exportName)
		return value, ok, nil
	}
	if value, ok := env.Get(name); ok {
		return value, true, nil
	}
	if class, ok := runtime.BuiltinErrorClass(name); ok {
		return class, true, nil
	}
	return nil, false, nil
}

func (e *Evaluator) evalDirCall(call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	if len(call.Arguments) > 1 {
		return nil, fmt.Errorf("dir expects zero or one argument")
	}
	if len(call.Arguments) == 0 {
		return stringList(env.Names()), nil
	}
	if call.Arguments[0].Name != nil {
		return nil, fmt.Errorf("dir does not accept named arguments")
	}
	if ident, ok := call.Arguments[0].Value.(*ast.Identifier); ok {
		if names, ok := e.dirImportedModule(ident.Value); ok {
			return stringList(names), nil
		}
	}
	value, err := e.evalExpression(call.Arguments[0].Value, env)
	if err != nil {
		return nil, err
	}
	return stringList(dirValue(value)), nil
}

func (e *Evaluator) evalDumpCall(call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	if len(call.Arguments) != 1 {
		return nil, fmt.Errorf("dump expects exactly one argument")
	}
	if call.Arguments[0].Name != nil {
		return nil, fmt.Errorf("dump does not accept named arguments")
	}
	value, err := e.evalExpression(call.Arguments[0].Value, env)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: native.DumpValue(value)}, nil
}

// Union of native functions and source exports, since dual-name modules make
// both reachable via `module.<member>`.
func (e *Evaluator) dirImportedModule(alias string) ([]string, bool) {
	canonical, ok := e.importNames[alias]
	if !ok {
		return nil, false
	}
	members := map[string]struct{}{}
	for _, name := range native.ModuleDirNames(canonical, CachedNativeModuleSymbols()) {
		members[name] = struct{}{}
	}
	if path, perr := e.resolveModulePath(canonical); perr == nil && !e.loading[path] {
		if module, err := e.loadUserModule(canonical, alias); err == nil {
			for _, name := range module.ExportNames() {
				members[name] = struct{}{}
			}
		}
	}
	if len(members) == 0 {
		return nil, false
	}
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, true
}

func (e *Evaluator) builtinModuleTypeExportNames(canonical string) []string {
	switch canonical {
	case "http":
		return []string{"Cookie", "Headers", "Request", "Response"}
	case "test":
		return []string{"Test"}
	case "json":
		return []string{"JsonStreamInterface"}
	case "xml":
		return []string{"XmlStreamInterface"}
	case "yaml":
		return []string{"YamlStreamInterface"}
	case "csv":
		return []string{"CsvStreamInterface"}
	case "log":
		return []string{"LogInterface"}
	default:
		return nil
	}
}

func dirValue(value runtime.Value) []string {
	names := []string{}
	switch value := value.(type) {
	case *runtime.Module:
		seen := map[string]bool{}
		for _, name := range value.ExportNames() {
			seen[name] = true
		}
		if native.IsNativeModule(value.Canonical) {
			for _, name := range native.ModuleDirNames(value.Canonical, CachedNativeModuleSymbols()) {
				seen[name] = true
			}
		}
		for name := range seen {
			names = append(names, name)
		}
	case *runtime.Class:
		seen := map[string]bool{}
		methods := map[string]string{}
		for class := value; class != nil; class = class.Parent {
			for _, field := range class.Fields {
				seen[field.Name] = true
			}
			addDeclaredNames(methods, class.Methods)
			addDeclaredNames(methods, class.StaticMethods)
			for name := range class.StaticValuesSnapshot() {
				seen[name] = true
			}
		}
		names = mergeDirNames(seen, methods)
	case *runtime.Instance:
		seen := map[string]bool{}
		methods := map[string]string{}
		for name := range value.Fields() {
			seen[name] = true
		}
		for class := value.Class; class != nil; class = class.Parent {
			for _, field := range class.Fields {
				seen[field.Name] = true
			}
			addDeclaredNames(methods, class.Methods)
		}
		names = mergeDirNames(seen, methods)
	case *runtime.EnumDef:
		methods := map[string]string{}
		addDeclaredNames(methods, value.Methods)
		names = mergeDirNames(dirNameSet(runtime.EnumBuiltinMemberNames(value, false)), methods)
	case runtime.EnumVariant:
		if value.Enum != nil {
			methods := map[string]string{}
			addDeclaredNames(methods, value.Enum.Methods)
			names = mergeDirNames(dirNameSet(runtime.EnumBuiltinMemberNames(value.Enum, true)), methods)
		}
	case runtime.Dict:
		names = primitiveMethodNamesFor("dict")
	case runtime.Set:
		names = primitiveMethodNamesFor("set")
	case *runtime.List:
		names = primitiveMethodNamesFor("list")
	case runtime.String:
		names = primitiveMethodNamesFor("string")
	case runtime.Bytes:
		names = primitiveMethodNamesFor("bytes")
	case runtime.Range:
		names = primitiveMethodNamesFor("range")
	case runtime.SmallInt, runtime.Int:
		names = primitiveMethodNamesFor("int")
	case runtime.Decimal:
		names = primitiveMethodNamesFor("decimal")
	case runtime.Float:
		names = primitiveMethodNamesFor("float")
	case runtime.Bool:
		names = primitiveMethodNamesFor("bool")
	case runtime.NativeObject:
		names = nativeObjectMethods(value.Kind)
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
	return names
}

func nativeObjectMethods(kind string) []string {
	switch kind {
	case "IOBuffer":
		return []string{"close", "length", "reset", "toString", "write", "writeln"}
	case "IOStream":
		return []string{"close", "read", "readAll", "readBytes", "toString", "write", "writeBytes", "writeln"}
	case "IOCapture":
		return []string{"bytes", "close", "read", "readAll", "readBytes", "reset", "toString", "write", "writeBytes", "writeln"}
	case "JsonReader", "XmlReader", "CsvReader", "YamlReader":
		return []string{"close", "next"}
	default:
		return nil
	}
}

func stringList(names []string) *runtime.List {
	elements := make([]runtime.Value, 0, len(names))
	for _, name := range names {
		elements = append(elements, runtime.String{Value: name})
	}
	return &runtime.List{Elements: elements}
}

func (e *Evaluator) reflectDecorators(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects value and optional decorator name", call.Callee.String())
	}
	filter, err := optionalDecoratorName(call, args)
	if err != nil {
		return nil, err
	}
	if overloaded, ok := args[0].(runtime.OverloadedFunction); ok {
		return e.overloadedDecoratorListValue(overloaded, filter)
	}
	decorators, target, env, err := reflectTargetDecorators(call, args[0])
	if err != nil {
		return nil, err
	}
	return e.decoratorListValue(decorators, target, filter, env)
}

func (e *Evaluator) reflectHasDecorator(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects value and decorator name", call.Callee.String())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s decorator name must be string", call.Callee.String())
	}
	if overloaded, ok := args[0].(runtime.OverloadedFunction); ok {
		for _, overload := range overloaded.Overloads {
			if hasExactDecorator(overload.Decorators, name.Value) {
				return runtime.Bool{Value: true}, nil
			}
		}
		return runtime.Bool{Value: false}, nil
	}
	decorators, _, _, err := reflectTargetDecorators(call, args[0])
	if err != nil {
		return nil, err
	}
	return runtime.Bool{Value: hasExactDecorator(decorators, name.Value)}, nil
}

func hasExactDecorator(decorators []ast.Decorator, name string) bool {
	for _, decorator := range decorators {
		if decorator.Name != nil && decorator.Name.Value == name {
			return true
		}
	}
	return false
}

func (e *Evaluator) reflectDecorator(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects value and decorator name", call.Callee.String())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s decorator name must be string", call.Callee.String())
	}
	if overloaded, ok := args[0].(runtime.OverloadedFunction); ok {
		for overloadIndex, overload := range overloaded.Overloads {
			target := reflectFunctionTarget(overload)
			for position, decorator := range overload.Decorators {
				if decorator.Name.Value == name.Value {
					return e.decoratorValue(decorator, target, position, overloadIndex, reflectDeclaringEnv(overload))
				}
			}
		}
		return runtime.Null{}, nil
	}
	decorators, target, env, err := reflectTargetDecorators(call, args[0])
	if err != nil {
		return nil, err
	}
	for position, decorator := range decorators {
		if decorator.Name.Value == name.Value {
			return e.decoratorValue(decorator, target, position, 0, env)
		}
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) reflectParameters(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects value", call.Callee.String())
	}
	fn, ok := e.reflectFunctionMetadataValue(args[0])
	if !ok {
		return nil, fmt.Errorf("%s expects function or method, got %s", call.Callee.String(), args[0].TypeName())
	}
	var source *runtime.Function
	switch value := args[0].(type) {
	case runtime.Function:
		source = &value
	case runtime.OverloadedFunction:
		if len(value.Overloads) > 0 {
			source = &value.Overloads[0]
		}
	}
	if source != nil {
		var err error
		fn, err = e.functionMetadataWithParameterDecorators(*source)
		if err != nil {
			return nil, err
		}
	}
	scope := reflectDeclaringEnv(args[0])
	values := make([]runtime.Value, 0, len(fn.Parameters))
	for _, parameter := range fn.Parameters {
		entry := parameterMetadataValue(parameter).(runtime.Dict)
		className, elementName := runtime.ParameterClassNames(parameter.Type)
		putDict(entry.Entries, "class", e.resolveScopedClass(className, scope))
		putDict(entry.Entries, "elementClass", e.resolveScopedClass(elementName, scope))
		putDict(entry.Entries, "valueClass", e.resolveScopedClass(runtime.DictValueClassName(parameter.Type), scope))
		values = append(values, entry)
	}
	return &runtime.List{Elements: values}, nil
}

func reflectDeclaringEnv(value runtime.Value) *runtime.Environment {
	var fn runtime.Function
	switch v := value.(type) {
	case runtime.Function:
		fn = v
		if v.Bound != nil && len(v.Bound.Overloads) > 0 {
			fn = v.Bound.Overloads[0]
		}
	case runtime.OverloadedFunction:
		if len(v.Overloads) == 0 {
			return nil
		}
		fn = v.Overloads[0]
	default:
		return nil
	}
	if fn.OriginalEnv != nil {
		return fn.OriginalEnv
	}
	return fn.Env
}

// writtenTypeName spells a name as scope's source writes it, where an import wins over a module path of the same name.
func writtenTypeName(name string, scope *runtime.Environment) string {
	if prefix, member, qualified := cutLastDot(name); qualified && scope != nil {
		if module, ok := scope.GetModule(prefix); ok && module.Canonical != "" {
			return module.Canonical + "." + member
		}
	}
	return name
}

func (e *Evaluator) resolveScopedClass(name string, scope *runtime.Environment) runtime.Value {
	if name == "" || scope == nil {
		return runtime.Null{}
	}
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		canonical, member := name[:dot], name[dot+1:]
		canonical = e.typeModule(canonical, scope)
		if class, ok := e.classInModule(canonical, member); ok {
			return class
		}
		if value, ok := e.NativeMemberValue(canonical, member); ok {
			if class, isClass := value.(*runtime.Class); isClass {
				return class
			}
		}
		return runtime.Null{}
	}
	if value, ok := scope.Get(name); ok {
		if class, ok := value.(*runtime.Class); ok && class.Env != nil {
			return class
		}
	}
	return runtime.Null{}
}

// reflectInstancesAsClasses makes the functions that accept an instance answer for its class, error values included.
func (e *Evaluator) reflectInstancesAsClasses(fns map[string]builtinFunc) map[string]builtinFunc {
	for name, fn := range fns {
		if !runtime.ReflectsErrorAsClass(name) {
			continue
		}
		inner, name := fn, name
		instanceAsClass := runtime.ReflectsInstanceAsClass(name)
		fns[name] = func(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
			if len(args) > 0 {
				if errValue, ok := runtime.ReflectedErrorClass(name, args[0]); ok {
					if class := runtime.ErrorClassOf(errValue); class != nil {
						args = append([]runtime.Value{class}, args[1:]...)
					}
				} else if value, ok := args[0].(*runtime.Instance); ok && instanceAsClass && value != nil && value.Class != nil {
					args = append([]runtime.Value{value.Class}, args[1:]...)
				}
			}
			return inner(call, args)
		}
	}
	return fns
}

func (e *Evaluator) classInModule(module, name string) (*runtime.Class, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if class, ok := cur.moduleClasses[module+"."+name]; ok {
			return class, true
		}
	}
	return nil, false
}

func (e *Evaluator) reflectReturnClass(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects value", call.Callee.String())
	}
	fn, ok := e.reflectFunctionMetadataValue(args[0])
	if !ok {
		return nil, fmt.Errorf("%s expects function or method, got %s", call.Callee.String(), args[0].TypeName())
	}
	scope := reflectDeclaringEnv(args[0])
	className, elementName := runtime.ParameterClassNames(fn.ReturnType)
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "class", e.resolveScopedClass(className, scope))
	putDict(entries, "elementClass", e.resolveScopedClass(elementName, scope))
	putDict(entries, "valueClass", e.resolveScopedClass(runtime.DictValueClassName(fn.ReturnType), scope))
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) reflectResolveClass(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects scope and type name", call.Callee.String())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s type name must be string, got %s", call.Callee.String(), args[1].TypeName())
	}
	var scope *runtime.Environment
	if class, isClass := args[0].(*runtime.Class); isClass {
		if runtime.IsBuiltinClass(class) {
			return runtime.Null{}, nil
		}
		scope = class.Env
	} else if _, isFn := e.reflectFunctionMetadataValue(args[0]); isFn {
		scope = reflectDeclaringEnv(args[0])
	} else {
		return nil, fmt.Errorf("%s expects function, method, class or instance, got %s", call.Callee.String(), args[0].TypeName())
	}
	if !runtime.IsPlainClassName(name.Value) {
		return runtime.Null{}, nil
	}
	return e.resolveScopedClass(writtenTypeName(name.Value, scope), scope), nil
}

func (e *Evaluator) reflectReturnType(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects value", call.Callee.String())
	}
	fn, ok := e.reflectFunctionMetadataValue(args[0])
	if !ok {
		return nil, fmt.Errorf("%s expects function or method, got %s", call.Callee.String(), args[0].TypeName())
	}
	return runtime.String{Value: fn.ReturnType}, nil
}

func (e *Evaluator) reflectFunctionName(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects value", call.Callee.String())
	}
	fn, ok := e.reflectFunctionMetadataValue(args[0])
	if !ok {
		return nil, fmt.Errorf("%s expects function or method, got %s", call.Callee.String(), args[0].TypeName())
	}
	return runtime.DeclaredFunctionName(fn.Name), nil
}

func (e *Evaluator) reflectDoc(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	doc, ok, err := e.reflectDocText(call, args)
	if err != nil || !ok {
		return nil, err
	}
	if doc == "" {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: doc}, nil
}

func (e *Evaluator) reflectDocs(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	doc, ok, err := e.reflectDocText(call, args)
	if err != nil || !ok {
		return nil, err
	}
	if doc == "" {
		return runtime.Null{}, nil
	}
	return docMetadataValue(doc), nil
}

func (e *Evaluator) reflectDocText(call *ast.CallExpression, args []runtime.Value) (string, bool, error) {
	if len(args) != 1 {
		return "", false, fmt.Errorf("%s expects value", call.Callee.String())
	}
	if fn, ok := e.reflectFunctionMetadataValue(args[0]); ok {
		return fn.Doc, true, nil
	}
	if _, primitive := primitiveTypeMetadata(args[0]); !primitive {
		if metadata, err := reflectClassMetadataValue(call, args); err == nil {
			return metadata.Doc, true, nil
		}
	}
	if iface, ok := args[0].(*runtime.Interface); ok {
		return iface.Doc, true, nil
	}
	if variant, ok := args[0].(runtime.EnumVariant); ok && variant.Enum != nil {
		return variant.Enum.Doc, true, nil
	}
	return "", false, fmt.Errorf("%s expects function, method, class, or interface, got %s", call.Callee.String(), args[0].TypeName())
}

func docMetadataValue(doc string) runtime.Dict {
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
	putDict(entries, "text", runtime.String{Value: doc})
	putDict(entries, "summary", runtime.String{Value: summary})
	putDict(entries, "body", runtime.String{Value: body})
	putDict(entries, "lines", &runtime.List{Elements: lineValues})
	return runtime.DictFromEntries(entries, nil)
}

func reflectExports(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects module", call.Callee.String())
	}
	module, ok := args[0].(*runtime.Module)
	if !ok {
		return nil, fmt.Errorf("%s expects module, got %s", call.Callee.String(), args[0].TypeName())
	}
	return stringList(dirValue(module)), nil
}

func reflectTypeOf(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects value", call.Callee.String())
	}
	return runtime.Type{Name: args[0].TypeName()}, nil
}

// reflectLocation returns the source position of a function or class
// declaration as `{module, line, column}`. Returns null when the
// value carries no recorded location.
func (e *Evaluator) reflectLocation(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects value", call.Callee.String())
	}
	makeDict := func(module string, line, column int64) runtime.Dict {
		if module == "" {
			// The entry module runs as "": report its declared name, as a built binary does.
			module = e.entryModule
		}
		entries := map[string]runtime.DictEntry{}
		putDict(entries, "module", runtime.String{Value: module})
		putDict(entries, "line", runtime.NewInt64(line))
		putDict(entries, "column", runtime.NewInt64(column))
		return runtime.DictFromEntries(entries, nil)
	}
	switch v := args[0].(type) {
	case runtime.DecoratorTarget:
		if v.Function != nil && (v.Function.DefLine != 0 || v.Function.DefColumn != 0) {
			return makeDict(v.Function.Module, v.Function.DefLine, v.Function.DefColumn), nil
		}
		if v.Class != nil && (v.Class.DefLine != 0 || v.Class.DefColumn != 0) {
			return makeDict(v.Class.Module, v.Class.DefLine, v.Class.DefColumn), nil
		}
	case runtime.Function:
		if v.Metadata != nil && (v.Metadata.DefLine != 0 || v.Metadata.DefColumn != 0) {
			return makeDict(v.Metadata.Module, v.Metadata.DefLine, v.Metadata.DefColumn), nil
		}
		if v.DefinitionLine != 0 || v.DefinitionColumn != 0 {
			return makeDict(v.DefinitionModule, int64(v.DefinitionLine), int64(v.DefinitionColumn)), nil
		}
	case *runtime.Class:
		if v != nil && (v.DefinitionLine != 0 || v.DefinitionColumn != 0) {
			return makeDict(v.DefinitionModule, int64(v.DefinitionLine), int64(v.DefinitionColumn)), nil
		}
	case *runtime.Instance:
		if v != nil && v.Class != nil && (v.Class.DefinitionLine != 0 || v.Class.DefinitionColumn != 0) {
			return makeDict(v.Class.DefinitionModule, int64(v.Class.DefinitionLine), int64(v.Class.DefinitionColumn)), nil
		}
	case *runtime.Interface:
		if v != nil && (v.DefinitionLine != 0 || v.DefinitionColumn != 0) {
			return makeDict(v.Module, int64(v.DefinitionLine), int64(v.DefinitionColumn)), nil
		}
	case *runtime.EnumDef:
		if v != nil && (v.DefLine != 0 || v.DefColumn != 0) {
			return makeDict(v.Module, v.DefLine, v.DefColumn), nil
		}
	case runtime.EnumVariant:
		if v.Enum != nil && (v.Enum.DefLine != 0 || v.Enum.DefColumn != 0) {
			return makeDict(v.Enum.Module, v.Enum.DefLine, v.Enum.DefColumn), nil
		}
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) reflectFields(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects class and optional inherited flag", call.Callee.String())
	}
	if len(args) == 1 {
		return e.reflectOwnFields(call, args)
	}
	inherited, ok := args[1].(runtime.Bool)
	if !ok {
		return nil, fmt.Errorf("%s inherited must be bool", call.Callee.String())
	}
	if !inherited.Value {
		return e.reflectOwnFields(call, args[:1])
	}
	cls, ok := classForReflectFields(args[0])
	if !ok || cls == nil {
		return e.reflectOwnFields(call, args[:1])
	}
	seen := map[string]bool{}
	out := []runtime.Value{}
	for c := cls; c != nil; c = c.Parent {
		own, err := e.reflectOwnFields(call, []runtime.Value{c})
		if err != nil {
			return nil, err
		}
		for _, entry := range own.(*runtime.List).Elements {
			dict := entry.(runtime.Dict)
			name := dict.EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String).Value
			if seen[name] {
				continue
			}
			seen[name] = true
			putDict(dict.Entries, "declaringClass", c)
			out = append(out, dict)
		}
	}
	return &runtime.List{Elements: out}, nil
}

func (e *Evaluator) reflectOwnFields(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	// Prefer structured field metadata - matches the
	// `reflect.parameters` shape (each entry {name, type, nullable,
	// hasDefault}). When the value is a *runtime.Class or an
	// instance we can read the actual Field structs; for
	// bytecode-class or compile-time metadata we fall back to the
	// name-only list wrapped in dicts.
	if cls, ok := classForReflectFields(args[0]); ok && cls != nil {
		entries := make([]runtime.Value, 0, len(cls.Fields))
		for _, field := range cls.Fields {
			fd := map[string]runtime.DictEntry{}
			putDict(fd, "name", runtime.String{Value: field.Name})
			putDict(fd, "type", runtime.String{Value: writtenTypeString(field.Type)})
			declared := field.CheckType
			if declared == nil {
				declared = field.Type
			}
			putDict(fd, "nullable", runtime.Bool{Value: runtime.DeclaresNull(declared)})
			putDict(fd, "hasDefault", runtime.Bool{Value: field.Default != nil})
			if field.Doc == "" {
				putDict(fd, "doc", runtime.Null{})
			} else {
				putDict(fd, "doc", runtime.String{Value: field.Doc})
			}
			decs, derr := e.decoratorListValue(field.Decorators, "field", "", cls.Env)
			if derr != nil {
				return nil, derr
			}
			putDict(fd, "decorators", decs)
			className, elementName := runtime.ParameterClassNames(typeRefToString(field.Type))
			putDict(fd, "class", e.resolveScopedClass(className, cls.Env))
			putDict(fd, "elementClass", e.resolveScopedClass(elementName, cls.Env))
			putDict(fd, "valueClass", e.resolveScopedClass(runtime.DictValueClassName(typeRefToString(field.Type)), cls.Env))
			entries = append(entries, runtime.DictFromEntries(fd, nil))
		}
		sort.SliceStable(entries, func(i, j int) bool {
			a := entries[i].(runtime.Dict).EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String).Value
			b := entries[j].(runtime.Dict).EntryValue(native.DictKey(runtime.String{Value: "name"})).(runtime.String).Value
			return a < b
		})
		return &runtime.List{Elements: entries}, nil
	}
	metadata, err := reflectClassMetadataValue(call, args)
	if err != nil {
		return nil, err
	}
	entries := make([]runtime.Value, 0, len(metadata.Fields))
	for _, name := range metadata.Fields {
		fd := map[string]runtime.DictEntry{}
		putDict(fd, "name", runtime.String{Value: name})
		putDict(fd, "type", runtime.String{Value: "any"})
		putDict(fd, "nullable", runtime.Bool{Value: false})
		putDict(fd, "hasDefault", runtime.Bool{Value: false})
		entries = append(entries, runtime.DictFromEntries(fd, nil))
	}
	return &runtime.List{Elements: entries}, nil
}

func classForReflectFields(v runtime.Value) (*runtime.Class, bool) {
	switch x := v.(type) {
	case *runtime.Class:
		return x, true
	case *runtime.Instance:
		if x != nil {
			return x.Class, true
		}
	}
	return nil, false
}

func writtenTypeString(t *ast.TypeRef) string {
	if t == nil {
		return "any"
	}
	return t.WrittenString()
}

func typeRefToString(t *ast.TypeRef) string {
	if t == nil {
		return "any"
	}
	return t.String()
}

func reflectMethods(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) == 1 {
		if variant, ok := args[0].(runtime.EnumVariant); ok && variant.Enum != nil {
			args = []runtime.Value{variant.Enum}
		}
	}
	metadata, err := reflectClassMetadataValue(call, args)
	if err != nil {
		return nil, err
	}
	methods := append([]string(nil), metadata.Methods...)
	sort.Strings(methods)
	return stringList(methods), nil
}

func reflectStaticMethods(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	metadata, err := reflectClassMetadataValue(call, args)
	if err != nil {
		return nil, err
	}
	return stringList(metadata.StaticMethods), nil
}

func reflectParentClass(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects class", call.Callee.String())
	}
	class, ok := classForReflectFields(args[0])
	if !ok || class == nil || class.Parent == nil {
		return runtime.Null{}, nil
	}
	if class.Parent.Env == nil && !runtime.IsBuiltinErrorClassValue(class.Parent) {
		return runtime.Null{}, nil
	}
	return class.Parent, nil
}

func reflectParent(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	metadata, err := reflectClassMetadataValue(call, args)
	if err != nil {
		return nil, err
	}
	if metadata.Parent == "" {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: metadata.Parent}, nil
}

// reflectGetField reads a single field off an instance by name.
// Returns null when the field doesn't exist on the instance's
// class (rather than erroring) so callers driving framework-style
// reflection don't need a separate `hasField` probe.
func reflectGetField(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects (instance, fieldName)", call.Callee.String())
	}
	instance, ok := args[0].(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s expects instance, got %s", call.Callee.String(), args[0].TypeName())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s field name must be string", call.Callee.String())
	}
	if v, hit := instance.GetField(name.Value); hit {
		return v, nil
	}
	return runtime.Null{}, nil
}

// reflectSetField assigns a value to a named field on an instance.
// Returns the same instance (allowing fluent chaining). Field
// existence is not validated up-front: the assign succeeds and the
// field becomes part of the instance's field map. This matches the
// permissive shape that framework code (Gebweb's @Assert /
// @ApiResource PATCH) needs.
func (e *Evaluator) reflectSetField(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("%s expects (instance, fieldName, value)", call.Callee.String())
	}
	instance, ok := args[0].(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s expects instance, got %s", call.Callee.String(), args[0].TypeName())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s field name must be string", call.Callee.String())
	}
	args[2] = widenFieldValue(instance, name.Value, args[2])
	if err := checkFieldWrite(instance, name.Value, args[2]); err != nil {
		return nil, err
	}
	locked := e.lockProgramWrite()
	instance.SetField(name.Value, args[2])
	runtime.UnlockProgramWrite(locked)
	return instance, nil
}

// reflectClassName returns the class's own name regardless of whether
// the argument is a class value, an instance, or a primitive. For a
// class value `reflect.typeOf` returns the meta-string "class" - this
// builtin returns the class's actual identifier (e.g. "UserRepo").
// Returns null when the argument carries no class identity (closures,
// modules, ...). Symmetric with `reflect.class(name)` which goes the
// other way.
func reflectClassName(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	if iface, ok := args[0].(*runtime.Interface); ok && iface != nil {
		return runtime.String{Value: bareInterfaceName(iface.Name)}, nil
	}
	metadata, err := reflectClassMetadataValue(call, args)
	if err == nil && metadata.Name != "" {
		return runtime.String{Value: metadata.Name}, nil
	}
	/* className is total: for primitives and other values without
	 * class metadata, return the runtime type name (symmetric with
	 * how reflect.typeOf handles instances). */
	return runtime.String{Value: args[0].TypeName()}, nil
}

func reflectInterfaces(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	metadata, err := reflectClassMetadataValue(call, args)
	if err != nil {
		return nil, err
	}
	return stringList(metadata.Interfaces), nil
}

func (e *Evaluator) reflectConstructorsResolved(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	result, err := e.reflectConstructors(call, args)
	if err != nil || len(args) != 1 {
		return result, err
	}
	class, ok := classForReflectFields(args[0])
	overloads, isList := result.(*runtime.List)
	if !ok || class == nil || !isList {
		return result, nil
	}
	for _, overload := range overloads.Elements {
		params, isParams := overload.(*runtime.List)
		if !isParams {
			continue
		}
		for _, param := range params.Elements {
			dict, isDict := param.(runtime.Dict)
			if !isDict {
				continue
			}
			typ, _ := dict.EntryValue(native.DictKey(runtime.String{Value: "type"})).(runtime.String)
			className, elementName := runtime.ParameterClassNames(typ.Value)
			putDict(dict.Entries, "class", e.resolveScopedClass(className, class.Env))
			putDict(dict.Entries, "elementClass", e.resolveScopedClass(elementName, class.Env))
			putDict(dict.Entries, "valueClass", e.resolveScopedClass(runtime.DictValueClassName(typ.Value), class.Env))
		}
	}
	return result, nil
}

func (e *Evaluator) reflectConstructors(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects class", call.Callee.String())
	}
	switch value := args[0].(type) {
	case *runtime.Class:
		overloads := make([]runtime.Value, 0, len(value.Constructors))
		for _, ctor := range value.Constructors {
			md, err := e.functionMetadataWithParameterDecorators(ctor)
			if err != nil {
				return nil, err
			}
			paramValues := make([]runtime.Value, 0, len(md.Parameters))
			for _, p := range md.Parameters {
				paramValues = append(paramValues, parameterMetadataValue(p))
			}
			overloads = append(overloads, &runtime.List{Elements: paramValues})
		}
		return &runtime.List{Elements: overloads}, nil
	case runtime.BytecodeClass:
		overloads := make([]runtime.Value, 0, len(value.ConstructorMetadata))
		for _, md := range value.ConstructorMetadata {
			paramValues := make([]runtime.Value, 0, len(md.Parameters))
			for _, p := range md.Parameters {
				paramValues = append(paramValues, parameterMetadataValue(p))
			}
			overloads = append(overloads, &runtime.List{Elements: paramValues})
		}
		return &runtime.List{Elements: overloads}, nil
	case runtime.DecoratorTarget:
		if value.Class != nil {
			return &runtime.List{Elements: []runtime.Value{}}, nil
		}
	}
	return nil, fmt.Errorf("%s expects class or instance, got %s", call.Callee.String(), args[0].TypeName())
}

func reflectTypeParameters(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects class or interface", call.Callee.String())
	}
	switch v := args[0].(type) {
	case *runtime.Class:
		return stringList(v.TypeParameters), nil
	case *runtime.Interface:
		return stringList(v.TypeParameters), nil
	}
	return nil, fmt.Errorf("%s expects class or interface, got %s", call.Callee.String(), args[0].TypeName())
}

func reflectParentType(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects class", call.Callee.String())
	}
	class, ok := args[0].(*runtime.Class)
	if !ok {
		return nil, fmt.Errorf("%s expects class, got %s", call.Callee.String(), args[0].TypeName())
	}
	if text, ok := class.ParentTypeText(); ok {
		return runtime.String{Value: text}, nil
	}
	return runtime.Null{}, nil
}

func reflectEnumCases(_ *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	enum, err := native.ReflectEnumTarget("enumCases", args)
	if err != nil {
		return nil, err
	}
	return native.ReflectEnumCases(enum), nil
}

func reflectEnumBacking(_ *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	enum, err := native.ReflectEnumTarget("enumBacking", args)
	if err != nil {
		return nil, err
	}
	return native.ReflectEnumBacking(enum), nil
}

func (e *Evaluator) reflectResolveEnum(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects scope and type name", call.Callee.String())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s type name must be string, got %s", call.Callee.String(), args[1].TypeName())
	}
	var scope *runtime.Environment
	if class, isClass := args[0].(*runtime.Class); isClass {
		if runtime.IsBuiltinClass(class) {
			return runtime.Null{}, nil
		}
		scope = class.Env
	} else if _, isFn := e.reflectFunctionMetadataValue(args[0]); isFn {
		scope = reflectDeclaringEnv(args[0])
	} else {
		return nil, fmt.Errorf("%s expects function, method, class or instance, got %s", call.Callee.String(), args[0].TypeName())
	}
	if !runtime.IsPlainClassName(name.Value) || scope == nil {
		return runtime.Null{}, nil
	}
	if canonical, member, qualified := cutLastDot(writtenTypeName(name.Value, scope)); qualified {
		canonical = e.typeModule(canonical, scope)
		if enum, ok := e.enumInModule(canonical, member); ok {
			return enum, nil
		}
		if value, ok := e.NativeMemberValue(canonical, member); ok {
			if enum, isEnum := value.(*runtime.EnumDef); isEnum {
				return enum, nil
			}
		}
		return runtime.Null{}, nil
	}
	if value, ok := scope.Get(name.Value); ok {
		if enum, isEnum := value.(*runtime.EnumDef); isEnum {
			return enum, nil
		}
	}
	return runtime.Null{}, nil
}

// enumInModule finds an enum declared in module, exported or not.
func (e *Evaluator) enumInModule(module, name string) (*runtime.EnumDef, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		loaded, ok := cur.modules[module]
		if !ok || loaded.Env == nil {
			continue
		}
		if value, found := loaded.Env.Get(name); found {
			if enum, isEnum := value.(*runtime.EnumDef); isEnum && enum.Module == module && enum.Name == name {
				return enum, true
			}
		}
	}
	return nil, false
}

func reflectTypeBindings(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects instance", call.Callee.String())
	}
	entries := map[string]runtime.DictEntry{}
	switch v := args[0].(type) {
	case *runtime.Instance:
		for name, typeName := range v.TypeBindings {
			putDict(entries, name, runtime.String{Value: runtime.DisplayTypeText(typeName)})
		}
	case *runtime.List:
		if len(runtime.CollectionElementTypes(v)) >= 1 {
			putDict(entries, "T", runtime.String{Value: runtime.DisplayTypeText(elementTagBase(runtime.CollectionElementTypes(v)[0]))})
		}
	case runtime.Set:
		if len(runtime.CollectionElementTypes(v)) >= 1 {
			putDict(entries, "T", runtime.String{Value: runtime.DisplayTypeText(elementTagBase(runtime.CollectionElementTypes(v)[0]))})
		}
	case runtime.Dict:
		if len(runtime.CollectionElementTypes(v)) >= 2 {
			putDict(entries, "K", runtime.String{Value: runtime.DisplayTypeText(elementTagBase(runtime.CollectionElementTypes(v)[0]))})
			putDict(entries, "V", runtime.String{Value: runtime.DisplayTypeText(elementTagBase(runtime.CollectionElementTypes(v)[1]))})
		}
	default:
		return nil, fmt.Errorf("%s expects instance or generic collection, got %s", call.Callee.String(), args[0].TypeName())
	}
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) reflectInterfaceMethods(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects interface", call.Callee.String())
	}
	iface, ok := args[0].(*runtime.Interface)
	if !ok {
		return nil, fmt.Errorf("%s expects interface, got %s", call.Callee.String(), args[0].TypeName())
	}
	type methodEntry struct {
		name string
		val  runtime.Value
	}
	methods := make([]methodEntry, 0, len(iface.Methods))
	for _, sig := range iface.Methods {
		name := ""
		if sig.Name != nil {
			name = sig.Name.Value
		}
		params := make([]runtime.Value, 0, len(sig.Parameters))
		for _, param := range sig.Parameters {
			pname := ""
			if param.Name != nil {
				pname = param.Name.Value
			}
			ptype := "any"
			if param.Type != nil {
				ptype = param.Type.String()
			}
			decorators, err := e.decoratorsMetadataFromAST(param.Decorators, "parameter", iface.Env)
			if err != nil {
				return nil, err
			}
			pm := runtime.ParameterMetadata{
				Name:       pname,
				Type:       ptype,
				Variadic:   param.Variadic,
				HasDefault: param.Default != nil,
				Decorators: decorators,
			}
			params = append(params, parameterMetadataValue(pm))
		}
		rt := "void"
		if sig.ReturnType != nil {
			rt = sig.ReturnType.String()
		}
		entries := map[string]runtime.DictEntry{}
		putDict(entries, "name", runtime.String{Value: name})
		if sig.Doc == "" {
			putDict(entries, "doc", runtime.Null{})
		} else {
			putDict(entries, "doc", runtime.String{Value: sig.Doc})
		}
		putDict(entries, "parameters", &runtime.List{Elements: params})
		putDict(entries, "returnType", runtime.String{Value: rt})
		methods = append(methods, methodEntry{name: strings.ToLower(name), val: runtime.DictFromEntries(entries, nil)})
	}
	sort.Slice(methods, func(i, j int) bool { return methods[i].name < methods[j].name })
	values := make([]runtime.Value, len(methods))
	for i, m := range methods {
		values[i] = m.val
	}
	return &runtime.List{Elements: values}, nil
}

func reflectInterfaceParents(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects interface", call.Callee.String())
	}
	iface, ok := args[0].(*runtime.Interface)
	if !ok {
		return nil, fmt.Errorf("%s expects interface, got %s", call.Callee.String(), args[0].TypeName())
	}
	names := make([]string, 0, len(iface.Parents))
	for _, parent := range iface.Parents {
		names = append(names, parent.Name)
	}
	sort.Strings(names)
	return stringList(names), nil
}

func classMetadataFromEnum(enum *runtime.EnumDef) runtime.ClassMetadata {
	methods := map[string]string{}
	for name, overloads := range enum.Methods {
		methods[name] = reflectedFunctionName(name, overloads)
	}
	md := runtime.ClassMetadata{Name: enum.Name, Doc: enum.Doc, Module: enum.Module, Methods: sortedStringMapValues(methods)}
	md.Interfaces = append(md.Interfaces, enum.Implements...)
	sort.Strings(md.Interfaces)
	return md
}

func reflectClassMetadataValue(call *ast.CallExpression, args []runtime.Value) (runtime.ClassMetadata, error) {
	if len(args) != 1 {
		return runtime.ClassMetadata{}, fmt.Errorf("%s expects class", call.Callee.String())
	}
	switch value := args[0].(type) {
	case *runtime.Class:
		return classMetadataFromRuntimeClass(value), nil
	case *runtime.Instance:
		// Accept an instance for symmetry with the VM: framework
		// code that holds an instance shouldn't have to recover the
		// class from its name.
		if value != nil && value.Class != nil {
			return classMetadataFromRuntimeClass(value.Class), nil
		}
	case runtime.Error:
		return runtime.ClassMetadata{Name: value.Class}, nil
	case runtime.DecoratorTarget:
		if value.Class != nil {
			return *value.Class, nil
		}
	case runtime.BytecodeClass:
		return classMetadataFromBytecodeClass(value), nil
	case *runtime.EnumDef:
		return classMetadataFromEnum(value), nil
	}
	// Built-in primitive reflection: list / dict / set / string /
	// bytes / range expose their method table via the curated table
	// in primitiveTypeMetadata. Last-resort lookup so interface
	// names (passed in as strings from the compile-time path) get a
	// chance at their proper handler upstream.
	if md, ok := primitiveTypeMetadata(args[0]); ok {
		return md, nil
	}
	return runtime.ClassMetadata{}, fmt.Errorf("%s expects class, got %s", call.Callee.String(), args[0].TypeName())
}

// primitiveTypeMetadata returns a synthetic ClassMetadata describing the
// method surface of a built-in primitive value (list, dict, set, string,
// bytes, range). The reflect.* API uses this so framework code can
// introspect primitives the same way it introspects user-defined classes.
func primitiveTypeMetadata(value runtime.Value) (runtime.ClassMetadata, bool) {
	switch value.(type) {
	case *runtime.List:
		return runtime.ClassMetadata{
			Name:    "list",
			Methods: primitiveMethodNamesFor("list"),
		}, true
	case runtime.Dict:
		return runtime.ClassMetadata{
			Name:    "dict",
			Methods: primitiveMethodNamesFor("dict"),
		}, true
	case runtime.Set:
		return runtime.ClassMetadata{
			Name:    "set",
			Methods: primitiveMethodNamesFor("set"),
		}, true
	case runtime.String:
		return runtime.ClassMetadata{
			Name:    "string",
			Methods: primitiveMethodNamesFor("string"),
		}, true
	case runtime.Bytes:
		return runtime.ClassMetadata{
			Name:    "bytes",
			Methods: primitiveMethodNamesFor("bytes"),
		}, true
	case runtime.Range:
		return runtime.ClassMetadata{
			Name:    "range",
			Methods: primitiveMethodNamesFor("range"),
		}, true
	}
	return runtime.ClassMetadata{}, false
}

// primitiveMethodNamesFor returns a sorted list of method names for a
// primitive type. The list is curated rather than introspected from the
// dispatch tables because some method names share an implementation and
// some have different effective surfaces per type.
func primitiveMethodNamesFor(typeName string) []string {
	return append([]string(nil), native.PrimitiveMethods[typeName]...)
}

func classMetadataFromRuntimeClass(class *runtime.Class) runtime.ClassMetadata {
	metadata := runtime.ClassMetadata{Name: class.Name, Doc: class.Doc}
	if class.Parent != nil {
		metadata.Parent = class.Parent.Name
	}
	for _, field := range class.Fields {
		metadata.Fields = append(metadata.Fields, field.Name)
	}
	methods := map[string]string{}
	for name, overloads := range class.Methods {
		methods[name] = reflectedFunctionName(name, overloads)
	}
	staticMethods := map[string]string{}
	for name, overloads := range class.StaticMethods {
		staticMethods[name] = reflectedFunctionName(name, overloads)
	}
	for _, iface := range class.Implements {
		metadata.Interfaces = append(metadata.Interfaces, iface.Name)
	}
	sort.Strings(metadata.Fields)
	metadata.Methods = sortedStringMapValues(methods)
	metadata.StaticMethods = sortedStringMapValues(staticMethods)
	sort.Strings(metadata.Interfaces)
	return metadata
}

func classMetadataFromBytecodeClass(class runtime.BytecodeClass) runtime.ClassMetadata {
	methods := map[string]string{}
	for name, overloads := range class.MethodMetadata {
		methods[name] = reflectedFunctionMetadataName(name, overloads)
	}
	staticMethods := map[string]string{}
	for name, overloads := range class.StaticMetadata {
		staticMethods[name] = reflectedFunctionMetadataName(name, overloads)
	}
	metadata := runtime.ClassMetadata{
		Name:          class.Name,
		Doc:           class.Doc,
		Parent:        class.Parent,
		Fields:        append([]string(nil), class.Fields...),
		Methods:       sortedStringMapValues(methods),
		StaticMethods: sortedStringMapValues(staticMethods),
		Interfaces:    append([]string(nil), class.Interfaces...),
	}
	sort.Strings(metadata.Fields)
	sort.Strings(metadata.Interfaces)
	return metadata
}

// addDeclaredNames records each method's declared spelling under its lowered key; the first (most derived) wins.
func addDeclaredNames(into map[string]string, methods map[string][]runtime.Function) {
	for key, overloads := range methods {
		if _, ok := into[key]; !ok {
			into[key] = reflectedFunctionName(key, overloads)
		}
	}
}

func dirNameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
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

func reflectedFunctionName(fallback string, overloads []runtime.Function) string {
	if len(overloads) > 0 && overloads[0].Name != "" {
		return overloads[0].Name
	}
	return fallback
}

func reflectedFunctionMetadataName(fallback string, overloads []runtime.FunctionMetadata) string {
	if len(overloads) > 0 && overloads[0].Name != "" {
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

func reflectedMethodOverloads(class *runtime.Class, name string) []runtime.Function {
	for current := class; current != nil; current = current.Parent {
		if methods := current.Methods[strings.ToLower(name)]; len(methods) > 0 {
			return methods
		}
	}
	return nil
}

// reflectMethodBound is the evaluator-bound variant. It captures the live
// Evaluator so the returned bound method runs against the same module
// loader / state instead of a fresh stub Evaluator that can't resolve
// imported modules (gebweb.notFound, etc.).
func (e *Evaluator) reflectMethodBound(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects class or instance and method name", call.Callee.String())
	}
	if variant, ok := args[0].(runtime.EnumVariant); ok {
		name, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s method name must be string", call.Callee.String())
		}
		if method, found := e.lookupEnumMethod(variant.Enum, name.Value); found {
			return enumMethodValue(method, variant, name.Value), nil
		}
		return runtime.Null{}, nil
	}
	if enum, ok := args[0].(*runtime.EnumDef); ok {
		name, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s method name must be string", call.Callee.String())
		}
		return e.unboundEnumMethodFunction(enum, name.Value), nil
	}
	instance, bound := args[0].(*runtime.Instance)
	class, err := reflectClassArg(call, args[0])
	if err != nil {
		return nil, err
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s method name must be string", call.Callee.String())
	}
	if strings.HasPrefix(name.Value, "~") {
		return e.reflectDestructor(class, instance, name.Value), nil
	}
	overloads := reflectedMethodOverloads(class, name.Value)
	if len(overloads) == 0 {
		return runtime.Null{}, nil
	}
	if bound {
		return boundReflectMethodFunction(class.Name+"."+declaredMemberName(overloads, name.Value), lookupMethodOverloads(class, name.Value), instance, e), nil
	}
	method := overloads[0]
	if len(overloads) > 1 {
		method = withoutDefinitionPosition(method)
	}
	return e.unboundReflectMethodFunction(class, name.Value, method), nil
}

// withoutDefinitionPosition marks a value standing for an overload set, which has no single declaration to report.
func withoutDefinitionPosition(fn runtime.Function) runtime.Function {
	fn.DefinitionLine, fn.DefinitionColumn = 0, 0
	return fn
}

// reflectDestructor describes the class's own destructor, bound to instance or, for a class, taking the receiver first.
func (e *Evaluator) reflectDestructor(class *runtime.Class, instance *runtime.Instance, name string) runtime.Value {
	if class.Destructor == nil || !strings.EqualFold(class.Destructor.Name, name) {
		return runtime.Null{}
	}
	dtor := *class.Destructor
	fn := dtor
	fn.Bound, fn.Async, fn.IsGenerator = nil, false, false
	fn.Identity = runtime.NewFunctionIdentity()
	if instance != nil {
		return e.withInvoker(fn, func(invoker *Evaluator, args []runtime.Value) (runtime.Value, error) {
			if len(args) > 0 {
				return nil, fmt.Errorf("%s.%s expects at most 0 arguments, got %d", class.Name, dtor.Name, len(args))
			}
			return runtime.Null{}, invoker.destroy(class, instance)
		})
	}
	fn.ReceiverFirst = true
	return e.withInvoker(fn, func(invoker *Evaluator, args []runtime.Value) (runtime.Value, error) {
		receiver, err := unboundMethodReceiver(class.DeclaringModule(), class.Name, dtor.Name, args)
		if err != nil {
			return nil, err
		}
		if len(args) > 1 {
			return nil, fmt.Errorf("%s.%s expects at most 0 arguments, got %d", class.Name, dtor.Name, len(args)-1)
		}
		return runtime.Null{}, invoker.destroy(class, receiver)
	})
}

// withInvoker gives fn a body that runs on the evaluator making the call; e may be running its own program on another goroutine.
func (e *Evaluator) withInvoker(fn runtime.Function, call func(*Evaluator, []runtime.Value) (runtime.Value, error)) runtime.Function {
	fn.Native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return call(e, args)
	}
	fn.NativeFrom = func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if invoker, ok := caller.(*Evaluator); ok {
			return call(invoker, args)
		}
		return call(e, args)
	}
	return fn
}

// unboundReflectMethodFunction keeps the method's own metadata but takes the receiver as its first argument and dispatches on it.
func (e *Evaluator) unboundReflectMethodFunction(class *runtime.Class, name string, method runtime.Function) runtime.Function {
	fn := method
	fn.Bound, fn.Async, fn.IsGenerator, fn.ReceiverFirst = nil, false, false, true
	fn.UnboundClass = class
	fn.Identity = runtime.NewFunctionIdentity()
	return e.withInvoker(fn, func(invoker *Evaluator, args []runtime.Value) (runtime.Value, error) {
		receiver, err := unboundMethodReceiver(class.DeclaringModule(), class.Name, name, args)
		if err != nil {
			return nil, err
		}
		boundMethod := boundReflectMethodFunction(class.Name+"."+name, lookupMethodOverloads(receiver.Class, name), receiver, invoker)
		return invoker.applyFunction(boundMethod, args[1:])
	})
}

// unboundEnumMethodFunction is an enum method reflected from its enum: the variant is passed before the declared parameters.
func (e *Evaluator) unboundEnumMethodFunction(enum *runtime.EnumDef, name string) runtime.Value {
	overloads := enum.Methods[strings.ToLower(name)]
	if len(overloads) == 0 {
		return runtime.Null{}
	}
	fn := overloads[0]
	if len(overloads) > 1 {
		fn = withoutDefinitionPosition(fn)
	}
	declared := declaredMemberName(overloads, name)
	fn.Bound, fn.Async, fn.IsGenerator, fn.ReceiverFirst, fn.ForwardThis = nil, false, false, true, false
	fn.Identity = runtime.NewFunctionIdentity()
	return e.withInvoker(fn, func(invoker *Evaluator, args []runtime.Value) (runtime.Value, error) {
		if len(args) > 0 {
			if variant, ok := args[0].(runtime.EnumVariant); ok && runtime.SameEnumDef(variant.Enum, enum) {
				return invoker.evalMethodCall(variant, declared, args[1:])
			}
		}
		return nil, native.UnboundEnumReceiverError(enum.Name, declared, args)
	})
}

func unboundMethodReceiver(module, className, method string, args []runtime.Value) (*runtime.Instance, error) {
	got := "no arguments"
	if len(args) > 0 {
		if receiver, ok := args[0].(*runtime.Instance); ok && receiver != nil && runtime.InstanceClassMatchesExact(receiver.Class, module, className) {
			return receiver, nil
		}
		got = args[0].TypeName()
	}
	return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s.%s expects a %s instance as its first argument, got %s", className, method, className, got)}
}

func boundReflectMethodFunction(label string, overloads []runtime.Function, instance *runtime.Instance, host *Evaluator) runtime.Function {
	metadataSource := runtime.Function{}
	if len(overloads) > 0 {
		metadataSource = overloads[0]
	}
	if len(overloads) > 1 {
		metadataSource = withoutDefinitionPosition(metadataSource)
	}
	returnType := metadataSource.ReturnType
	if metadataSource.OriginalEnv != nil {
		returnType = metadataSource.OriginalReturnType
	}
	return runtime.Function{
		Bound: &runtime.BoundMethod{Label: label, Overloads: overloads, Instance: instance, Rebuild: func(overloads []runtime.Function, instance *runtime.Instance) runtime.Function {
			return boundReflectMethodFunction(label, overloads, instance, host)
		}},
		Name:             metadataSource.Name,
		OwnerClass:       metadataSource.OwnerClass,
		Doc:              metadataSource.Doc,
		Parameters:       append([]ast.Parameter(nil), metadataSource.CallParameters()...),
		ReturnType:       returnType,
		Decorators:       append([]ast.Decorator(nil), metadataSource.Decorators...),
		Target:           reflectFunctionTarget(metadataSource),
		Async:            metadataSource.Async,
		DefinitionModule: metadataSource.DefinitionModule,
		DefinitionLine:   metadataSource.DefinitionLine,
		DefinitionColumn: metadataSource.DefinitionColumn,
		DefinitionPath:   metadataSource.DefinitionPath,
		Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			method, err := selectOverload(label, overloads, args)
			if err != nil {
				return nil, err
			}
			ev := host
			if ev == nil {
				ev = evaluatorForNativeMethod(method)
			}
			return ev.applyFunctionWithThis(method, args, instance)
		},
	}
}

// overloadSetMethodValue is the value of an overloaded method name; each call selects the overload as a direct call would.
func (e *Evaluator) overloadSetMethodValue(label string, overloads []runtime.Function, instance *runtime.Instance) runtime.Function {
	fn := boundReflectMethodFunction(label, overloads, instance, e)
	fn.Async = false
	if instance != nil {
		fn.Identity = runtime.NewFunctionIdentity()
		return fn
	}
	// Static values have no receiver, so repeated reads of one overload set compare identical, as a single static does.
	key := strings.Builder{}
	key.WriteString("static-overloads:")
	for _, overload := range overloads {
		switch {
		case overload.Body != nil:
			fmt.Fprintf(&key, "%p,", overload.Body)
		case overload.Identity != nil:
			fmt.Fprintf(&key, "%p,", overload.Identity)
		default:
			fn.Identity = runtime.NewFunctionIdentity()
			return fn
		}
	}
	fn.Identity = runtime.StableFunctionIdentity(key.String())
	return fn
}

func evaluatorForNativeMethod(fn runtime.Function) *Evaluator {
	return &Evaluator{stdout: io.Discard, maxCallDepth: DefaultMaxCallDepth}
}

func (e *Evaluator) reflectStaticMethod(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects class and static method name", call.Callee.String())
	}
	class, ok := args[0].(*runtime.Class)
	if !ok {
		return nil, fmt.Errorf("%s expects class or instance, got %s", call.Callee.String(), args[0].TypeName())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s static method name must be string", call.Callee.String())
	}
	overloads := lookupStaticMethodOverloads(class, name.Value)
	if len(overloads) == 0 {
		return runtime.Null{}, nil
	}
	if len(overloads) == 1 {
		return overloads[0], nil
	}
	return e.overloadSetMethodValue(class.Name+"."+declaredMemberName(overloads, name.Value), overloads, nil), nil
}

// declaredMemberName spells a case-insensitively looked-up member as declared.
func declaredMemberName(overloads []runtime.Function, name string) string {
	if len(overloads) > 0 && strings.EqualFold(overloads[0].Name, name) {
		return overloads[0].Name
	}
	return name
}

func reflectClassArg(call *ast.CallExpression, value runtime.Value) (*runtime.Class, error) {
	switch value := value.(type) {
	case *runtime.Class:
		return value, nil
	case *runtime.Instance:
		return value.Class, nil
	default:
		return nil, fmt.Errorf("%s expects class or instance, got %s", call.Callee.String(), value.TypeName())
	}
}

func reflectFunctionValue(name string, overloads []runtime.Function) runtime.Value {
	if len(overloads) == 1 {
		return overloads[0]
	}
	return runtime.OverloadedFunction{Name: name, Overloads: append([]runtime.Function(nil), overloads...)}
}

func reflectTargetDecorators(call *ast.CallExpression, value runtime.Value) ([]ast.Decorator, string, *runtime.Environment, error) {
	switch value := value.(type) {
	case runtime.Function:
		return value.Decorators, reflectFunctionTarget(value), reflectDeclaringEnv(value), nil
	case *runtime.Class:
		return value.Decorators, "class", value.Env, nil
	case runtime.DecoratorTarget:
		return nil, value.Target, nil, nil
	default:
		return nil, "", nil, fmt.Errorf("%s expects function or class, got %s", call.Callee.String(), value.TypeName())
	}
}

func reflectFunctionTarget(fn runtime.Function) string {
	if fn.Target != "" {
		return fn.Target
	}
	return "function"
}

func (e *Evaluator) reflectFunctionMetadataValue(value runtime.Value) (runtime.FunctionMetadata, bool) {
	switch value := value.(type) {
	case runtime.Function:
		return e.functionMetadataFromRuntimeFunction(value), true
	case runtime.OverloadedFunction:
		if len(value.Overloads) == 0 {
			return runtime.FunctionMetadata{}, false
		}
		return e.functionMetadataFromRuntimeFunction(value.Overloads[0]), true
	case runtime.DecoratorTarget:
		if value.Function != nil {
			return *value.Function, true
		}
	case runtime.BytecodeFunction:
		return runtime.FunctionMetadata{
			Name:       value.Name,
			Target:     "function",
			Doc:        value.Doc,
			Parameters: append([]runtime.ParameterMetadata(nil), value.Parameters...),
			ReturnType: value.ReturnType,
			Async:      value.Async,
			Variadic:   value.Variadic,
			Decorators: append([]runtime.DecoratorMetadata(nil), value.Decorators...),
		}, true
	}
	return runtime.FunctionMetadata{}, false
}

func (e *Evaluator) functionMetadataFromRuntimeFunction(fn runtime.Function) runtime.FunctionMetadata {
	fn.Parameters = fn.CallParameters()
	if fn.OriginalEnv != nil {
		fn.ReturnType = fn.OriginalReturnType
	}
	parameters := make([]runtime.ParameterMetadata, 0, len(fn.Parameters))
	for _, param := range fn.Parameters {
		name := ""
		if param.Name != nil {
			name = param.Name.Value
		}
		typ := "any"
		if param.Type != nil {
			typ = param.Type.String()
		}
		parameters = append(parameters, runtime.ParameterMetadata{
			Name:       name,
			Type:       typ,
			Variadic:   param.Variadic,
			HasDefault: param.Default != nil,
		})
	}
	returnType := "void"
	if fn.ReturnType != nil {
		returnType = fn.ReturnType.String()
	}
	return runtime.FunctionMetadata{
		Name:       fn.Name,
		Target:     reflectFunctionTarget(fn),
		Doc:        fn.Doc,
		Parameters: parameters,
		ReturnType: returnType,
		Async:      fn.Async,
		Variadic:   len(fn.Parameters) > 0 && fn.Parameters[len(fn.Parameters)-1].Variadic,
	}
}

func optionalDecoratorName(call *ast.CallExpression, args []runtime.Value) (string, error) {
	if len(args) == 1 {
		return "", nil
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return "", fmt.Errorf("%s decorator name must be string", call.Callee.String())
	}
	return name.Value, nil
}

func (e *Evaluator) decoratorListValue(decorators []ast.Decorator, target string, filter string, env *runtime.Environment) (runtime.Value, error) {
	values := make([]runtime.Value, 0, len(decorators))
	for position, decorator := range decorators {
		if filter != "" && decorator.Name.Value != filter {
			continue
		}
		value, err := e.decoratorValue(decorator, target, position, 0, env)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return &runtime.List{Elements: values}, nil
}

func (e *Evaluator) overloadedDecoratorListValue(overloaded runtime.OverloadedFunction, filter string) (runtime.Value, error) {
	values := []runtime.Value{}
	for overloadIndex, overload := range overloaded.Overloads {
		target := reflectFunctionTarget(overload)
		for position, decorator := range overload.Decorators {
			if filter != "" && decorator.Name.Value != filter {
				continue
			}
			value, err := e.decoratorValue(decorator, target, position, overloadIndex, reflectDeclaringEnv(overload))
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
	}
	return &runtime.List{Elements: values}, nil
}

func (e *Evaluator) decoratorValue(decorator ast.Decorator, target string, position int, overload int, env *runtime.Environment) (runtime.Value, error) {
	entries := map[string]runtime.DictEntry{}
	name := ""
	if decorator.Name != nil {
		name = decorator.Name.Value
	}
	putDict(entries, "name", runtime.String{Value: name})
	putDict(entries, "target", runtime.String{Value: target})
	putDict(entries, "position", runtime.NewInt64(int64(position)))
	putDict(entries, "overload", runtime.NewInt64(int64(overload)))
	args := []runtime.Value{}
	namedArgs := map[string]runtime.DictEntry{}
	for _, arg := range decorator.Arguments {
		if arg.Spread {
			return nil, fmt.Errorf("decorator %s metadata does not support spread arguments", name)
		}
		value, err := e.decoratorArgValue(name, arg.Value, env)
		if err != nil {
			var refErr decoratorRefError
			if errors.As(err, &refErr) {
				return nil, err
			}
			return nil, fmt.Errorf("decorator %s metadata: %w", name, err)
		}
		if arg.Name != nil {
			putDict(namedArgs, arg.Name.Value, value)
		} else {
			args = append(args, value)
		}
	}
	putDict(entries, "args", &runtime.List{Elements: args})
	putDict(entries, "namedArgs", runtime.DictFromEntries(namedArgs, nil))
	putDict(entries, "line", runtime.NewInt64(int64(decorator.Token.Line)))
	putDict(entries, "column", runtime.NewInt64(int64(decorator.Token.Column)))
	return runtime.DictFromEntries(entries, nil), nil
}

func parameterMetadataValue(parameter runtime.ParameterMetadata) runtime.Value {
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "name", runtime.String{Value: parameter.Name})
	putDict(entries, "type", runtime.String{Value: parameter.Type})
	putDict(entries, "variadic", runtime.Bool{Value: parameter.Variadic})
	putDict(entries, "hasDefault", runtime.Bool{Value: parameter.HasDefault})
	if len(parameter.Decorators) > 0 {
		decValues := make([]runtime.Value, 0, len(parameter.Decorators))
		for _, dec := range parameter.Decorators {
			decValues = append(decValues, decoratorMetadataDictValue(dec))
		}
		putDict(entries, "decorators", &runtime.List{Elements: decValues})
	}
	return runtime.DictFromEntries(entries, nil)
}

func decoratorMetadataDictValue(metadata runtime.DecoratorMetadata) runtime.Value {
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "name", runtime.String{Value: metadata.Name})
	putDict(entries, "target", runtime.String{Value: metadata.Target})
	putDict(entries, "position", runtime.NewInt64(metadata.Position))
	putDict(entries, "overload", runtime.NewInt64(metadata.Overload))
	args := make([]runtime.Value, 0, len(metadata.Args))
	args = append(args, metadata.Args...)
	putDict(entries, "args", &runtime.List{Elements: args})
	namedArgs := map[string]runtime.DictEntry{}
	for k, v := range metadata.NamedArgs {
		putDict(namedArgs, k, v)
	}
	putDict(entries, "namedArgs", runtime.DictFromEntries(namedArgs, nil))
	putDict(entries, "line", runtime.NewInt64(metadata.Line))
	putDict(entries, "column", runtime.NewInt64(metadata.Column))
	return runtime.DictFromEntries(entries, nil)
}

func (e *Evaluator) functionMetadataWithParameterDecorators(fn runtime.Function) (runtime.FunctionMetadata, error) {
	metadata := e.functionMetadataFromRuntimeFunction(fn)
	for i, param := range fn.CallParameters() {
		decorators, err := e.decoratorsMetadataFromAST(param.Decorators, "parameter", reflectDeclaringEnv(fn))
		if err != nil {
			return runtime.FunctionMetadata{}, err
		}
		metadata.Parameters[i].Decorators = decorators
	}
	return metadata, nil
}

func (e *Evaluator) decoratorsMetadataFromAST(decorators []ast.Decorator, target string, env *runtime.Environment) ([]runtime.DecoratorMetadata, error) {
	if len(decorators) == 0 {
		return nil, nil
	}
	out := make([]runtime.DecoratorMetadata, 0, len(decorators))
	for position, dec := range decorators {
		item := runtime.DecoratorMetadata{
			Target:    target,
			Position:  int64(position),
			Line:      int64(dec.Token.Line),
			Column:    int64(dec.Token.Column),
			NamedArgs: map[string]runtime.Value{},
		}
		if dec.Name != nil {
			item.Name = dec.Name.Value
		}
		for _, arg := range dec.Arguments {
			value, err := e.decoratorArgValue(item.Name, arg.Value, env)
			if err != nil {
				return nil, err
			}
			if arg.Name != nil {
				item.NamedArgs[arg.Name.Value] = value
			} else {
				item.Args = append(item.Args, value)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// decoratorArgValue converts a decorator argument to its metadata value; type and function arguments evaluate in the declaring scope.
func (e *Evaluator) decoratorArgValue(decoratorName string, expr ast.Expression, env *runtime.Environment) (runtime.Value, error) {
	switch expr := expr.(type) {
	case *ast.StringLiteral:
		return runtime.String{Value: expr.Value}, nil
	case *ast.EmbeddedLiteral:
		if expr.Binary {
			return runtime.Bytes{Value: expr.Content}, nil
		}
		return runtime.String{Value: string(expr.Content)}, nil
	case *ast.IntegerLiteral:
		return runtime.NewIntLiteral(expr.Value)
	case *ast.DecimalLiteral:
		return runtime.NewDecimalLiteral(expr.Value)
	case *ast.FloatLiteral:
		stripped := strings.ReplaceAll(expr.Value[:len(expr.Value)-1], "_", "")
		value, err := strconv.ParseFloat(stripped, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid float literal %q", expr.Value)
		}
		return runtime.Float{Value: value}, nil
	case *ast.Literal:
		switch value := expr.Value.(type) {
		case bool:
			return runtime.Bool{Value: value}, nil
		case nil:
			return runtime.Null{}, nil
		default:
			return nil, fmt.Errorf("unsupported literal %v", expr.Value)
		}
	case *ast.PrefixExpression:
		if ast.InvalidDecoratorArgument(expr) == nil {
			return e.evalExpression(expr, runtime.NewEnvironment())
		}
		return nil, fmt.Errorf("unsupported decorator argument expression %s", expr.String())
	case *ast.ListLiteral:
		values := make([]runtime.Value, 0, len(expr.Elements))
		for _, element := range expr.Elements {
			value, err := e.decoratorArgValue(decoratorName, element, env)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return &runtime.List{Elements: values}, nil
	case *ast.DictLiteral:
		entries := map[string]runtime.DictEntry{}
		for _, entry := range expr.Entries {
			key, err := e.decoratorArgValue(decoratorName, entry.Key, env)
			if err != nil {
				return nil, err
			}
			value, err := e.decoratorArgValue(decoratorName, entry.Value, env)
			if err != nil {
				return nil, err
			}
			entries[native.DictKey(key)] = runtime.DictEntry{Key: key, Value: value}
		}
		return runtime.DictFromEntries(entries, nil), nil
	case *ast.SetLiteral:
		if ast.DecoratorHasReference(expr) {
			return nil, decoratorRefError{fmt.Sprintf("decorator @%s: a set cannot hold type or function arguments", decoratorName)}
		}
		entries := map[string]runtime.SetEntry{}
		for _, element := range expr.Elements {
			value, err := e.decoratorArgValue(decoratorName, element, env)
			if err != nil {
				return nil, err
			}
			entries[native.DictKey(value)] = runtime.SetEntry{Value: value}
		}
		return runtime.NewSet(entries), nil
	default:
		kind := ast.DecoratorReferenceKind(expr)
		if kind == "" || env == nil {
			return nil, fmt.Errorf("unsupported decorator argument expression %s", expr.String())
		}
		value, err := e.evalExpression(expr, env)
		if err != nil {
			return nil, err
		}
		if kind == "type" && !isTypeValue(value) {
			return nil, decoratorRefError{fmt.Sprintf("decorator @%s: argument %s must be a literal, a type, or a function", decoratorName, expr.String())}
		}
		return value, nil
	}
}

type decoratorRefError struct{ message string }

func (err decoratorRefError) Error() string { return err.message }

func bareInterfaceName(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		return name[dot+1:]
	}
	return name
}

func reflectIsBuiltin(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects class", call.Callee.String())
	}
	switch class := args[0].(type) {
	case *runtime.Class:
		return runtime.Bool{Value: runtime.IsBuiltinClass(class)}, nil
	case runtime.BytecodeClass, runtime.DecoratorTarget:
		return runtime.Bool{Value: false}, nil
	}
	return nil, fmt.Errorf("%s expects class, got %s", call.Callee.String(), args[0].TypeName())
}

// withBuiltin adds fn after the argument wrappers, so its arguments arrive unchanged.
func withBuiltin(fns map[string]builtinFunc, name string, fn builtinFunc) map[string]builtinFunc {
	fns[name] = fn
	return fns
}

func reflectReaches(_ *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("reflect.reaches expects (root, target)")
	}
	return runtime.Bool{Value: runtime.Reaches(args[0], args[1], closureCaptures)}, nil
}

// closureCaptures lists the variables a closure reads from enclosing function scopes, the set the VM captures as upvalues.
func closureCaptures(fn runtime.Function) []runtime.Value {
	names, all := bytecode.FreeVariables(fn.Parameters, fn.Body)
	return fn.Env.CapturedValues(names, all)
}
