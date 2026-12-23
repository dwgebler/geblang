package evaluator

import (
	"errors"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
	"slices"
	"sort"
	"strings"
	"sync"
)

func (e *Evaluator) applyCallableFunctionDecorators(fn runtime.Function, decorators []ast.Decorator, env *runtime.Environment) (result runtime.Function, err error) {
	declLine := e.currentLine
	defer func() {
		if err != nil {
			e.currentLine = declLine
		}
	}()
	current := fn
	current.DecoratorOriginal = true
	current.AsyncInline = fn.Async
	wrapped := false
	for i := len(decorators) - 1; i >= 0; i-- {
		decorator := decorators[i]
		if decorator.Name == nil {
			continue
		}
		value, ok := env.Get(decorator.Name.Value)
		if !ok {
			continue
		}
		args, err := e.decoratorCallArguments(current, decorator, env)
		if err != nil {
			return runtime.Function{}, err
		}
		var result runtime.Value
		switch callable := value.(type) {
		case runtime.Function:
			bound, ok := bindEvaluatedFunctionCallArguments(callable, args)
			if !ok {
				return runtime.Function{}, fmt.Errorf("decorator @%s cannot be called for %s: no matching overload for %s", decorator.Name.Value, fn.Name, decorator.Name.Value)
			}
			if mismatch := functionArgumentsMatchError(callable, bound, nil); mismatch != nil {
				return runtime.Function{}, decoratorCallError(mismatch, "decorator @"+decorator.Name.Value+" cannot be called for "+fn.Name+": ")
			}
			result, err = e.applyFunction(callable, bound)
		case runtime.OverloadedFunction:
			var matches []runtime.Function
			var matchedArgs [][]runtime.Value
			for _, overload := range callable.Overloads {
				bound, ok := bindEvaluatedFunctionCallArguments(overload, args)
				if !ok || !functionArgumentsMatch(overload, bound) {
					continue
				}
				matches = append(matches, overload)
				matchedArgs = append(matchedArgs, bound)
			}
			if len(matches) == 0 {
				return runtime.Function{}, fmt.Errorf("decorator @%s cannot be called for %s: no matching overload for %s", decorator.Name.Value, fn.Name, decorator.Name.Value)
			}
			if len(matches) > 1 {
				return runtime.Function{}, fmt.Errorf("decorator @%s cannot be called for %s: ambiguous overload for %s", decorator.Name.Value, fn.Name, decorator.Name.Value)
			}
			result, err = e.applyFunction(matches[0], matchedArgs[0])
		default:
			continue
		}
		if err != nil {
			return runtime.Function{}, decoratorCallError(err, "decorator @"+decorator.Name.Value+": ")
		}
		next, ok := result.(runtime.Function)
		if !ok {
			return runtime.Function{}, fmt.Errorf("decorator @%s must return function, got %s", decorator.Name.Value, result.TypeName())
		}
		if !decoratorWrapperCompatible(fn, next) {
			return runtime.Function{}, fmt.Errorf("decorator @%s returned incompatible wrapper for %s", decorator.Name.Value, fn.Name)
		}
		if !next.DecoratorOriginal && next.WrapperLabel == "" {
			next.WrapperLabel = functionDisplayName(next)
		}
		current = mergeDecoratedFunctionMetadata(fn, next)
		wrapped = true
	}
	if wrapped {
		current.OriginalParameters = fn.CallParameters()
		current.OriginalEnv = fn.Env
		current.OriginalReturnType = fn.ReturnType
		current.OriginalBody = fn.Body
		current.DecoratedAsync = fn.Async && !fn.IsGenerator
	} else {
		current.AsyncInline = false
	}
	return current, nil
}

func decoratorWrapperCompatible(original runtime.Function, wrapper runtime.Function) bool {
	origMin, origMax, origVariadic := functionArityRange(original.Parameters)
	wrapMin, wrapMax, wrapVariadic := functionArityRange(wrapper.Parameters)
	if wrapMin > origMin {
		return false
	}
	if origVariadic {
		return wrapVariadic
	}
	return wrapVariadic || wrapMax >= origMax
}

func functionArityRange(params []ast.Parameter) (int, int, bool) {
	variadic := len(params) > 0 && params[len(params)-1].Variadic
	min := len(params)
	if variadic {
		min--
	}
	for min > 0 && params[min-1].Default != nil {
		min--
	}
	return min, len(params), variadic
}

func (e *Evaluator) decoratorCallArguments(fn runtime.Function, decorator ast.Decorator, env *runtime.Environment) ([]evaluatedCallArg, error) {
	args := []evaluatedCallArg{{value: fn}}
	for _, arg := range decorator.Arguments {
		value, err := e.evalExpression(arg.Value, env)
		if err != nil {
			return nil, fmt.Errorf("decorator %s argument: %w", decorator.Name.Value, err)
		}
		if arg.Spread {
			list, ok := value.(*runtime.List)
			if !ok {
				return nil, fmt.Errorf("decorator %s spread argument must be a list", decorator.Name.Value)
			}
			for _, element := range list.Elements {
				args = append(args, evaluatedCallArg{value: element})
			}
			continue
		}
		name := ""
		if arg.Name != nil {
			name = arg.Name.Value
		}
		args = append(args, evaluatedCallArg{name: name, value: value})
	}
	return args, nil
}

func mergeDecoratedFunctionMetadata(original runtime.Function, decorated runtime.Function) runtime.Function {
	if decorated.Name == "" {
		decorated.Name = original.Name
	}
	if decorated.Doc == "" {
		decorated.Doc = original.Doc
	}
	if decorated.Target == "" {
		decorated.Target = original.Target
	}
	if len(decorated.Decorators) == 0 {
		decorated.Decorators = append([]ast.Decorator(nil), original.Decorators...)
	}
	if len(decorated.TypeParameters) == 0 {
		decorated.TypeParameters = append([]string(nil), original.TypeParameters...)
	}
	if !decorated.ForwardThis {
		decorated.ForwardThis = original.ForwardThis
	}
	return decorated
}

func (e *Evaluator) applyCallableClassDecorators(class *runtime.Class, decorators []ast.Decorator, env *runtime.Environment) (decorated runtime.Value, err error) {
	declLine := e.currentLine
	defer func() {
		if err != nil {
			e.currentLine = declLine
		}
	}()
	var current runtime.Value = class
	for i := len(decorators) - 1; i >= 0; i-- {
		decorator := decorators[i]
		if decorator.Name == nil {
			continue
		}
		value, ok := env.Get(decorator.Name.Value)
		if !ok {
			continue
		}
		args, err := e.decoratorClassCallArguments(current, decorator, env)
		if err != nil {
			return nil, err
		}
		var result runtime.Value
		switch callable := value.(type) {
		case runtime.Function:
			bound, ok := bindEvaluatedFunctionCallArguments(callable, args)
			if !ok {
				return nil, fmt.Errorf("decorator @%s cannot be called for class %s: no matching overload for %s", decorator.Name.Value, class.Name, decorator.Name.Value)
			}
			if mismatch := functionArgumentsMatchError(callable, bound, nil); mismatch != nil {
				return nil, decoratorCallError(mismatch, "decorator @"+decorator.Name.Value+" cannot be called for class "+class.Name+": ")
			}
			result, err = e.applyFunction(callable, bound)
		case runtime.OverloadedFunction:
			var matches []runtime.Function
			var matchedArgs [][]runtime.Value
			for _, overload := range callable.Overloads {
				bound, ok := bindEvaluatedFunctionCallArguments(overload, args)
				if !ok || !functionArgumentsMatch(overload, bound) {
					continue
				}
				matches = append(matches, overload)
				matchedArgs = append(matchedArgs, bound)
			}
			if len(matches) == 0 {
				return nil, fmt.Errorf("decorator @%s cannot be called for class %s: no matching overload for %s", decorator.Name.Value, class.Name, decorator.Name.Value)
			}
			if len(matches) > 1 {
				return nil, fmt.Errorf("decorator @%s cannot be called for class %s: ambiguous overload for %s", decorator.Name.Value, class.Name, decorator.Name.Value)
			}
			result, err = e.applyFunction(matches[0], matchedArgs[0])
		default:
			continue
		}
		if err != nil {
			return nil, decoratorCallError(err, "decorator @"+decorator.Name.Value+": ")
		}
		switch next := result.(type) {
		case *runtime.Class:
			current = mergeDecoratedClassMetadata(class, next)
		case runtime.Function, runtime.OverloadedFunction:
			current = result
		default:
			return nil, fmt.Errorf("decorator @%s must return class or callable, got %s", decorator.Name.Value, result.TypeName())
		}
	}
	return current, nil
}

func (e *Evaluator) decoratorClassCallArguments(class runtime.Value, decorator ast.Decorator, env *runtime.Environment) ([]evaluatedCallArg, error) {
	args := []evaluatedCallArg{{value: class}}
	for _, arg := range decorator.Arguments {
		value, err := e.evalExpression(arg.Value, env)
		if err != nil {
			return nil, fmt.Errorf("decorator %s argument: %w", decorator.Name.Value, err)
		}
		if arg.Spread {
			list, ok := value.(*runtime.List)
			if !ok {
				return nil, fmt.Errorf("decorator %s spread argument must be a list", decorator.Name.Value)
			}
			for _, element := range list.Elements {
				args = append(args, evaluatedCallArg{value: element})
			}
			continue
		}
		name := ""
		if arg.Name != nil {
			name = arg.Name.Value
		}
		args = append(args, evaluatedCallArg{name: name, value: value})
	}
	return args, nil
}

func mergeDecoratedClassMetadata(original *runtime.Class, decorated *runtime.Class) *runtime.Class {
	if decorated.Name == "" {
		decorated.Name = original.Name
	}
	if decorated.Doc == "" {
		decorated.Doc = original.Doc
	}
	if len(decorated.Decorators) == 0 {
		decorated.Decorators = original.Decorators
	}
	if len(decorated.TypeParameters) == 0 {
		decorated.TypeParameters = append([]string(nil), original.TypeParameters...)
	}
	if decorated.Module == "" {
		decorated.Module = original.Module
	}
	if decorated.Env == nil {
		decorated.Env = original.Env
	}
	return decorated
}

type interfaceDefault struct {
	method *ast.FunctionStatement
	owner  *runtime.Interface
}

// inheritedInterfaceDefaults lists iface's defaults plus those of its parents it does not redeclare, in declaration order.
func inheritedInterfaceDefaults(iface *runtime.Interface) []interfaceDefault {
	own := map[string]bool{}
	var out []interfaceDefault
	for _, def := range iface.Defaults {
		own[strings.ToLower(def.Name.Value)] = true
		out = append(out, interfaceDefault{def, iface})
	}
	for _, parent := range iface.Parents {
		for _, inherited := range inheritedInterfaceDefaults(parent) {
			if !own[strings.ToLower(inherited.method.Name.Value)] {
				out = append(out, inherited)
			}
		}
	}
	return out
}

func interfaceExtends(iface, ancestor *runtime.Interface) bool {
	for _, parent := range iface.Parents {
		if parent == ancestor || interfaceExtends(parent, ancestor) {
			return true
		}
	}
	return false
}

// mergeInterfaceMembers returns the class members plus inherited interface fields and defaults, leaving the AST untouched.
func mergeInterfaceMembers(stmt *ast.ClassStatement, ifaces []*runtime.Interface) ([]ast.Statement, error) {
	declaredMethods := map[string]bool{}
	declaredFields := map[string]bool{}
	for _, member := range stmt.Members {
		switch m := member.(type) {
		case *ast.FunctionStatement:
			declaredMethods[strings.ToLower(m.Name.Value)] = true
		case *ast.DeclarationStatement:
			if !strings.HasPrefix(m.Kind, "static") {
				declaredFields[strings.ToLower(m.Name.Value)] = true
			}
		}
	}
	defaults := defaultSet{}
	fieldSource := map[string]string{}
	fieldDecl := map[string]*ast.DeclarationStatement{}
	for _, iface := range ifaces {
		for _, inherited := range inheritedInterfaceDefaults(iface) {
			if declaredMethods[strings.ToLower(inherited.method.Name.Value)] {
				continue
			}
			if _, conflict := defaults.add(inherited); conflict != nil {
				return nil, fmt.Errorf("class %s inherits multiple defaults for %s from %s and %s; class must override", stmt.Name.Value, inherited.method.Name.Value, conflict.Name, inherited.owner.Name)
			}
		}
	}
	var fieldOrder []*ast.DeclarationStatement
	visited := map[*runtime.Interface]bool{}
	var collectFields func(*runtime.Interface) error
	collectFields = func(iface *runtime.Interface) error {
		if visited[iface] {
			return nil
		}
		visited[iface] = true
		for _, field := range iface.Fields {
			key := strings.ToLower(field.Name.Value)
			if declaredFields[key] {
				continue
			}
			if prev, seen := fieldSource[key]; seen {
				prevField := fieldDecl[key]
				if prevField.Type.String() != field.Type.String() {
					return fmt.Errorf("class %s inherits field %s from %s (%s) and %s (%s) with conflicting types", stmt.Name.Value, field.Name.Value, prev, prevField.Type.String(), iface.Name, field.Type.String())
				}
				continue
			}
			fieldSource[key] = iface.Name
			fieldDecl[key] = field
			fieldOrder = append(fieldOrder, field)
		}
		for _, parent := range iface.Parents {
			if err := collectFields(parent); err != nil {
				return err
			}
		}
		return nil
	}
	for _, iface := range ifaces {
		if err := collectFields(iface); err != nil {
			return nil, err
		}
	}
	members := append([]ast.Statement(nil), stmt.Members...)
	for _, field := range fieldOrder {
		members = append(members, field)
	}
	for _, key := range defaults.order {
		for _, def := range defaults.methods[key] {
			members = append(members, def)
		}
	}
	return members, nil
}

// defaultSet holds, per lowercased method name, the overloads one interface supplies.
type defaultSet struct {
	order   []string
	owner   map[string]*runtime.Interface
	methods map[string][]*ast.FunctionStatement
}

// add records inherited, keeping the most derived interface's overloads per name; conflict is the owner of an unrelated set.
func (d *defaultSet) add(inherited interfaceDefault) (changed defaultChange, conflict *runtime.Interface) {
	if d.owner == nil {
		d.owner = map[string]*runtime.Interface{}
		d.methods = map[string][]*ast.FunctionStatement{}
	}
	key := strings.ToLower(inherited.method.Name.Value)
	prev, seen := d.owner[key]
	if !seen {
		d.order = append(d.order, key)
	} else if prev != inherited.owner {
		if interfaceExtends(prev, inherited.owner) {
			return defaultUnchanged, nil
		}
		if !interfaceExtends(inherited.owner, prev) {
			return defaultUnchanged, prev
		}
		d.methods[key] = nil
		changed = defaultReplaced
	}
	d.owner[key] = inherited.owner
	if slices.Contains(d.methods[key], inherited.method) {
		return changed, nil
	}
	d.methods[key] = append(d.methods[key], inherited.method)
	if changed == defaultUnchanged {
		changed = defaultAdded
	}
	return changed, nil
}

type defaultChange int

const (
	defaultUnchanged defaultChange = iota
	defaultAdded
	defaultReplaced
)

func (e *Evaluator) buildInterface(stmt *ast.InterfaceStatement, env *runtime.Environment) (*runtime.Interface, error) {
	iface := &runtime.Interface{Env: env, Name: stmt.Name.Value, Doc: stmt.Doc, Module: e.currentModule, TypeParameters: typeParameterNames(stmt.Generics), Methods: e.resolveFunctionSignatures(stmt.Methods, env), Defaults: stmt.Defaults, Fields: stmt.Fields}
	iface.DefinitionPath = e.currentDebugPath()
	iface.DefinitionLine, iface.DefinitionColumn = stmt.Token.Line, stmt.Token.Column
	for _, parentRef := range stmt.Parents {
		parentValue, ok, err := e.resolveLinkedType(parentRef, env)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("parent interface %q is not declared", parentRef.Name)
		}
		parent, ok := parentValue.(*runtime.Interface)
		if !ok {
			return nil, fmt.Errorf("%q is not an interface", parentRef.Name)
		}
		iface.Parents = append(iface.Parents, parent)
		iface.ParentArguments = append(iface.ParentArguments, e.clauseTypeArguments(parentRef, iface.TypeParameters, env))
	}
	return iface, nil
}

// ensureBuiltinTypes installs the builtin classes once; concurrent async tasks share this evaluator.
func (e *Evaluator) ensureBuiltinTypes() error {
	if e.builtinTypesReady.Load() {
		return nil
	}
	e.builtinTypesMu.Lock()
	defer e.builtinTypesMu.Unlock()
	if e.builtinTypesReady.Load() {
		return nil
	}
	if e.httpRequestClass == nil || e.httpResponseClass == nil || e.dbConnectionClass == nil {
		if err := e.installBuiltinTypes(runtime.NewEnvironment()); err != nil {
			return err
		}
	}
	e.builtinTypesReady.Store(true)
	return nil
}

func (e *Evaluator) installBuiltinTypes(env *runtime.Environment) error {
	e.ensureBuiltinFunctions()
	testClass := &runtime.Class{
		Name:    "Test",
		Module:  "test",
		Fields:  []runtime.Field{},
		Methods: map[string][]runtime.Function{},
		Env:     env.MarkShared(),
	}
	for methodName := range native.TestBaseMethods {
		testClass.Methods[strings.ToLower(methodName)] = []runtime.Function{{Name: methodName, Native: e.nativeTestAssertion(methodName)}}
	}
	e.testClass = testClass
	classes := httpObjectClasses(env)
	for _, class := range classes {
		if strings.EqualFold(class.Name, "Request") {
			class.Module = "http"
			e.httpRequestClass = class
		}
		if strings.EqualFold(class.Name, "Response") {
			class.Module = "http"
			e.httpResponseClass = class
			httpResponseResultClassOnce.Do(func() { httpResponseResultClass = class })
		}
	}
	for _, class := range e.processObjectClasses() {
		if strings.EqualFold(class.Name, "Process") {
			e.processClass = class
		}
		if strings.EqualFold(class.Name, "Result") {
			e.processResultClass = class
		}
	}
	for _, class := range e.httpClientObjectClasses() {
		class.Module = "http"
		switch strings.ToLower(class.Name) {
		case "client":
			e.httpClientClass = class
		case "builder":
			e.httpBuilderClass = class
		case "cookiejar":
			e.httpCookieJarClass = class
		case "fetchstream":
			e.httpFetchStreamClass = class
		}
	}
	for _, class := range e.dbObjectClasses(env) {
		switch strings.ToLower(class.Name) {
		case "connection":
			e.dbConnectionClass = class
		case "transaction":
			e.dbTransactionClass = class
		case "statement":
			e.dbStatementClass = class
		case "rows":
			e.dbRowsClass = class
		}
	}
	return nil
}

func (e *Evaluator) buildEnum(stmt *ast.EnumStatement, env *runtime.Environment) (*runtime.EnumDef, error) {
	enum := &runtime.EnumDef{Name: stmt.Name.Value, Doc: stmt.Doc, DefLine: int64(stmt.Token.Line), DefColumn: int64(stmt.Token.Column), Module: e.currentModule}
	if stmt.BackingType != nil {
		enum.BackingType = stmt.BackingType.Name
	}
	for _, v := range stmt.Variants {
		backingValue, err := enumBackingValue(v.BackingValue)
		if err != nil {
			return nil, err
		}
		enum.Variants = append(enum.Variants, runtime.EnumVariantDefRuntime{
			Name:         v.Name.Value,
			FieldCount:   len(v.FieldTypes),
			BackingValue: backingValue,
			FieldTypes:   runtime.EnumPayloadTypes(v.FieldTypes),
		})
	}
	if len(stmt.Methods) > 0 {
		enum.Methods = map[string][]runtime.Function{}
		for _, member := range stmt.Methods {
			if err := checkEnumMethodCollision(enum, member.Name.Value); err != nil {
				return nil, err
			}
			fn := runtime.Function{Name: member.Name.Value, Doc: member.Doc, TypeParameters: typeParameterNames(member.Generics), TypeParamConstraints: typeParamConstraints(member.Generics), Parameters: e.resolveParameters(member.Parameters, env), ReturnType: e.resolveTypeRef(member.ReturnType, env), Body: member.Body, Env: env.MarkShared(), Decorators: member.Decorators, Target: "method", Async: member.Async, IsGenerator: ast.BlockContainsYield(member.Body), ForwardThis: true}
			fn.DefinitionPath = e.currentDebugPath()
			fn.DefinitionModule, fn.DefinitionLine, fn.DefinitionColumn = e.currentModule, member.Token.Line, member.Token.Column
			if len(member.Decorators) > 0 {
				e.currentLine = member.Token.Line
			}
			decorated, err := e.applyCallableFunctionDecorators(fn, member.Decorators, env)
			if err != nil {
				return nil, err
			}
			decorated.OwnerEnum = enum.Name
			key := strings.ToLower(member.Name.Value)
			enum.Methods[key] = append(enum.Methods[key], decorated)
		}
	}
	var enumIfaces []*runtime.Interface
	defaults := &defaultSet{}
	for _, ifaceRef := range stmt.Implements {
		ifaceValue, ok, err := e.resolveLinkedType(ifaceRef, env)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("interface %q is not declared", ifaceRef.Name)
		}
		iface, ok := ifaceValue.(*runtime.Interface)
		if !ok {
			return nil, fmt.Errorf("%q is not an interface", ifaceRef.Name)
		}
		enum.Implements = append(enum.Implements, iface.Name)
		enum.ImplementsArguments = append(enum.ImplementsArguments, e.clauseTypeArguments(ifaceRef, nil, env))
		enumIfaces = append(enumIfaces, iface)
		if enum.Methods == nil {
			enum.Methods = map[string][]runtime.Function{}
		}
		if err := e.foldInterfaceDefaultsIntoEnum(enum, iface, env, defaults); err != nil {
			return nil, err
		}
		if err := validateEnumInterfaceImplementation(enum, iface); err != nil {
			return nil, err
		}
	}
	enum.BindInterfaces(enumIfaces)
	return enum, nil
}

func enumBackingValue(expr ast.Expression) (runtime.Value, error) {
	switch lit := expr.(type) {
	case nil:
		return nil, nil
	case *ast.StringLiteral:
		return runtime.String{Value: lit.Value}, nil
	case *ast.IntegerLiteral:
		value, err := runtime.NewIntLiteral(lit.Value)
		if err != nil {
			return nil, err
		}
		if value.Value.IsInt64() {
			return runtime.SmallInt{Value: value.Value.Int64()}, nil
		}
		return value, nil
	case *ast.PrefixExpression:
		if lit.Operator == "-" {
			if intLit, ok := lit.Right.(*ast.IntegerLiteral); ok {
				value, err := runtime.NewIntLiteral("-" + intLit.Value)
				if err != nil {
					return nil, err
				}
				if value.Value.IsInt64() {
					return runtime.SmallInt{Value: value.Value.Int64()}, nil
				}
				return value, nil
			}
		}
	}
	return nil, fmt.Errorf("enum backing value must be a string or int literal")
}

// foldInterfaceDefaultsIntoEnum compiles an interface's default method bodies
// into the enum's method table for any method the enum leaves unimplemented.
func (e *Evaluator) foldInterfaceDefaultsIntoEnum(enum *runtime.EnumDef, iface *runtime.Interface, env *runtime.Environment, defaults *defaultSet) error {
	for _, inherited := range inheritedInterfaceDefaults(iface) {
		def, owner := inherited.method, inherited.owner
		key := strings.ToLower(def.Name.Value)
		if _, folded := defaults.owner[key]; !folded && len(enum.Methods[key]) > 0 {
			continue
		}
		change, conflict := defaults.add(inherited)
		if conflict != nil {
			return fmt.Errorf("enum %s inherits multiple defaults for %s from %s and %s; enum must override", enum.Name, def.Name.Value, conflict.Name, owner.Name)
		}
		if change == defaultUnchanged {
			continue
		}
		if change == defaultReplaced {
			enum.Methods[key] = nil
		}
		if err := checkEnumMethodCollision(enum, def.Name.Value); err != nil {
			return err
		}
		methodEnv := env
		if owner.Env != nil {
			methodEnv = owner.Env
		}
		fn := runtime.Function{Name: def.Name.Value, Doc: def.Doc, TypeParameters: append(typeParameterNames(def.Generics), owner.TypeParameters...), TypeParamConstraints: typeParamConstraints(def.Generics), Parameters: e.resolveParameters(def.Parameters, methodEnv), ReturnType: e.resolveTypeRef(def.ReturnType, methodEnv), Body: def.Body, Env: methodEnv.MarkShared(), Decorators: def.Decorators, Target: "method", Async: def.Async, IsGenerator: ast.BlockContainsYield(def.Body), ForwardThis: true}
		fn.DefinitionPath = e.currentDebugPath()
		fn.DefinitionModule, fn.DefinitionLine, fn.DefinitionColumn = owner.Module, def.Token.Line, def.Token.Column
		fn.ClassTypeParameters = owner.TypeParameters
		fn.DefaultOwnerModule, fn.DefaultOwnerName = owner.Module, owner.Name
		if owner.DefinitionPath != "" {
			fn.DefinitionPath = owner.DefinitionPath
		}
		fn.OwnerEnum = enum.Name
		enum.Methods[key] = append(enum.Methods[key], fn)
	}
	return nil
}

func (e *Evaluator) lookupEnumMethod(enum *runtime.EnumDef, name string) (runtime.Function, bool) {
	methods := enum.Methods[strings.ToLower(name)]
	if len(methods) == 0 {
		return runtime.Function{}, false
	}
	return methods[0], true
}

// checkEnumMethodCollision rejects a method whose name shadows a variant's
// built-in data accessor (`variant`, `fields`, or a numeric field index).
func checkEnumMethodCollision(enum *runtime.EnumDef, name string) error {
	switch strings.ToLower(name) {
	case "variant", "fields":
		return fmt.Errorf("enum %s method %q collides with a built-in variant accessor", enum.Name, name)
	case "value":
		if enum.BackingType != "" {
			return fmt.Errorf("enum %s method %q collides with a built-in variant accessor", enum.Name, name)
		}
	}
	return nil
}

func interfaceHasDefault(iface *runtime.Interface, name string) bool {
	for _, def := range iface.Defaults {
		if def.Name != nil && strings.EqualFold(def.Name.Value, name) {
			return true
		}
	}
	for _, parent := range iface.Parents {
		if interfaceHasDefault(parent, name) {
			return true
		}
	}
	return false
}

func validateEnumInterfaceImplementation(enum *runtime.EnumDef, iface *runtime.Interface) error {
	for _, parent := range iface.Parents {
		if err := validateEnumInterfaceImplementation(enum, parent); err != nil {
			return err
		}
	}
	for _, sig := range iface.Methods {
		found := false
		for _, method := range enum.Methods[strings.ToLower(sig.Name.Value)] {
			if len(method.Parameters) == len(sig.Parameters) {
				found = true
				break
			}
		}
		if !found {
			// An interface default supplies the body when the enum omits it.
			if interfaceHasDefault(iface, sig.Name.Value) {
				continue
			}
			return fmt.Errorf("enum %s implements %s but is missing compatible method %s", enum.Name, iface.Name, sig.Name.Value)
		}
	}
	return nil
}

func enumVariantField(ev runtime.EnumVariant, name string) (runtime.Value, error) {
	switch name {
	case "variant":
		return runtime.String{Value: ev.Variant}, nil
	case "fields":
		return &runtime.List{Elements: ev.Fields}, nil
	case "value":
		if value, ok := runtime.EnumVariantBackingValue(ev); ok {
			return value, nil
		}
	}
	return nil, fmt.Errorf("enum variant %s.%s has no field %s", ev.Enum.Name, ev.Variant, name)
}

// runClassBodyEffects runs static initialisers and member decorators with the name bound to the undecorated class; it unbinds before class decorators run.
func (e *Evaluator) runClassBodyEffects(name string, class *runtime.Class, effects []func() error, env *runtime.Environment) error {
	if len(effects) == 0 {
		return nil
	}
	if err := env.Define(name, class, true); err != nil {
		return err
	}
	defer env.Delete(name)
	for _, run := range effects {
		if err := run(); err != nil {
			return err
		}
	}
	return nil
}

// buildClass builds the class and returns its computed static initialisers and member decorators, to run in member order once the class name binds.
func (e *Evaluator) buildClass(stmt *ast.ClassStatement, env *runtime.Environment) (*runtime.Class, []func() error, error) {
	var effects []func() error
	effect := func(run func() error) error {
		effects = append(effects, run)
		return nil
	}
	classTypeParams := typeParameterNames(stmt.Generics)
	classTypeParamConstraints := typeParamConstraints(stmt.Generics)
	class := &runtime.Class{
		Name:                 stmt.Name.Value,
		Doc:                  stmt.Doc,
		TypeParameters:       classTypeParams,
		TypeParamConstraints: classTypeParamConstraints,
		Decorators:           stmt.Decorators,
		Fields:               []runtime.Field{},
		Methods:              map[string][]runtime.Function{},
		StaticMethods:        map[string][]runtime.Function{},
		StaticValues:         map[string]runtime.Value{},
		FieldChecks:          &sync.Map{},
		Env:                  env.MarkShared(),
		DefinitionModule:     e.currentModule,
		DefinitionPath:       e.currentDebugPath(),
		DefinitionLine:       stmt.Token.Line,
		DefinitionColumn:     stmt.Token.Column,
		Declared:             true,
	}
	if stmt.Extends != nil {
		class.ParentType = stmt.Extends.String()
		if isBuiltinErrorClass(stmt.Extends.Name) {
			class.Parent, _ = runtime.BuiltinErrorClass(stmt.Extends.Name)
			e.errorClassParents[class.Name] = stmt.Extends.Name
		} else {
			parentValue, ok, err := e.resolveLinkedType(stmt.Extends, env)
			if err != nil {
				return nil, nil, err
			}
			if !ok {
				return nil, nil, fmt.Errorf("parent class %q is not declared", stmt.Extends.Name)
			}
			parent, ok := parentValue.(*runtime.Class)
			if !ok {
				return nil, nil, fmt.Errorf("%q is not a class", stmt.Extends.Name)
			}
			class.Parent = parent
			class.ParentArguments = e.clauseTypeArguments(stmt.Extends, class.TypeParameters, env)
			if isErrorDerived(class) {
				e.errorClassParents[class.Name] = parent.Name
			}
		}
	}
	implementedIfaces := make([]*runtime.Interface, 0, len(stmt.Implements))
	for _, ifaceRef := range stmt.Implements {
		ifaceValue, ok, err := e.resolveLinkedType(ifaceRef, env)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, fmt.Errorf("interface %q is not declared", ifaceRef.Name)
		}
		iface, ok := ifaceValue.(*runtime.Interface)
		if !ok {
			return nil, nil, fmt.Errorf("%q is not an interface", ifaceRef.Name)
		}
		class.Implements = append(class.Implements, iface)
		class.ImplementsArguments = append(class.ImplementsArguments, e.clauseTypeArguments(ifaceRef, class.TypeParameters, env))
		implementedIfaces = append(implementedIfaces, iface)
	}
	members, err := mergeInterfaceMembers(stmt, implementedIfaces)
	if err != nil {
		return nil, nil, err
	}
	defaultOwners := map[*ast.FunctionStatement]*runtime.Interface{}
	var recordDefaults func(*runtime.Interface)
	recordDefaults = func(iface *runtime.Interface) {
		for _, parent := range iface.Parents {
			recordDefaults(parent)
		}
		for _, method := range iface.Defaults {
			defaultOwners[method] = iface
		}
	}
	for _, iface := range implementedIfaces {
		recordDefaults(iface)
	}
	dtorNext := stmt.DestructorNext()
	dtorEffectAt := -1
	for _, member := range members {
		if dtorNext != nil && member == dtorNext {
			dtorEffectAt = len(effects)
		}
		switch member := member.(type) {
		case *ast.DeclarationStatement:
			if member.Name == nil {
				continue
			}
			if member.Kind == "static const" || member.Kind == "static let" {
				staticType := e.resolveTypeRef(member.Type, env)
				if staticType != nil {
					if class.StaticTypes == nil {
						class.StaticTypes = map[string]*ast.TypeRef{}
					}
					class.StaticTypes[member.Name.Value] = staticType
				}
				decorated := len(member.Decorators) > 0 && member.Value != nil
				if len(member.Decorators) > 0 {
					if class.StaticFieldDecorators == nil {
						class.StaticFieldDecorators = map[string][]ast.Decorator{}
					}
					class.StaticFieldDecorators[member.Name.Value] = member.Decorators
				}
				initialise := func(barrier bool) error {
					value := runtime.Value(runtime.Null{})
					if member.Value != nil {
						e.currentLine = member.Token.Line
						evaluated, err := e.evalExpressionWithExpectedType(member.Value, env, staticType)
						if err != nil {
							return err
						}
						value = evaluated
						if barrier {
							if value, err = e.applyStaticFieldDecorators(class, member.Name.Value, value); err != nil {
								return err
							}
						}
						value = widenStaticValue(class, member.Name.Value, value)
						if err := checkStaticWrite(class, member.Name.Value, value); err != nil {
							return err
						}
					}
					class.SetStaticValue(member.Name.Value, value)
					return nil
				}
				// Literal statics hold their value from definition, as the VM stores them as constants; decorators run in member order.
				if member.Value == nil || ast.IsConstantDefault(member.Value) {
					if err := initialise(false); err != nil {
						return nil, nil, err
					}
					if !decorated {
						continue
					}
				} else {
					class.SetStaticValue(member.Name.Value, runtime.Null{})
				}
				if err := effect(func() error { return initialise(true) }); err != nil {
					return nil, nil, err
				}
				continue
			}
			if strings.HasPrefix(member.Kind, "static ") {
				return nil, nil, fmt.Errorf("only static const and static let class members are supported")
			}
			fieldDecs := member.Decorators
			if hasImmutableFieldDecoratorEval(member.Decorators) {
				if member.Value != nil {
					return nil, nil, fmt.Errorf("@immutable field %q may not declare a default value", member.Name.Value)
				}
				class.ImmutableFields = append(class.ImmutableFields, member.Name.Value)
				fieldDecs = withoutImmutableDecoratorEval(member.Decorators)
			}
			class.Fields = append(class.Fields, runtime.Field{Name: member.Name.Value, Type: member.Type, CheckType: e.resolveTypeRef(member.Type, env), Default: member.Value, DefaultLine: member.Token.Line, Doc: member.Doc, Decorators: fieldDecs})
		case *ast.FunctionStatement:
			target := "method"
			if member.Static {
				target = "staticMethod"
			}
			lexicalParams, lexicalConstraints := classTypeParams, classTypeParamConstraints
			owner := defaultOwners[member]
			if owner != nil {
				lexicalParams, lexicalConstraints = owner.TypeParameters, nil
			}
			methodEnv := env
			if owner != nil && owner.Env != nil {
				methodEnv = owner.Env
			}
			methodTypeParams := append(typeParameterNames(member.Generics), lexicalParams...)
			fn := runtime.Function{Name: member.Name.Value, Doc: member.Doc, TypeParameters: methodTypeParams, TypeParamConstraints: mergeTypeParamConstraints(typeParamConstraints(member.Generics), lexicalConstraints), Parameters: e.resolveParameters(member.Parameters, methodEnv), ReturnType: e.resolveTypeRef(member.ReturnType, methodEnv), Body: member.Body, Env: methodEnv.MarkShared(), Decorators: member.Decorators, Target: target, Async: member.Async, IsGenerator: ast.BlockContainsYield(member.Body), ForwardThis: !member.Static}
			fn.DefinitionPath = e.currentDebugPath()
			fn.DefinitionModule, fn.DefinitionLine, fn.DefinitionColumn = e.currentModule, member.Token.Line, member.Token.Column
			fn.ClassTypeParameters = lexicalParams
			if owner != nil {
				fn.DefinitionPath = owner.DefinitionPath
				fn.DefinitionModule = owner.Module
				fn.DefaultOwnerModule, fn.DefaultOwnerName = owner.Module, owner.Name
			}
			undecorated := fn
			fn.DecoratorOriginal = true
			fn.OwnerClass = class
			var store func(runtime.Function)
			if member.Static {
				key := strings.ToLower(member.Name.Value)
				index := len(class.StaticMethods[key])
				class.StaticMethods[key] = append(class.StaticMethods[key], fn)
				store = func(f runtime.Function) { class.StaticMethods[key][index] = f }
			} else if member.Name.Value == stmt.Name.Value {
				index := len(class.Constructors)
				class.Constructors = append(class.Constructors, fn)
				store = func(f runtime.Function) { class.Constructors[index] = f }
			} else {
				key := strings.ToLower(member.Name.Value)
				index := len(class.Methods[key])
				class.Methods[key] = append(class.Methods[key], fn)
				store = func(f runtime.Function) { class.Methods[key][index] = f }
			}
			if len(member.Decorators) == 0 {
				continue
			}
			if err := effect(func() error {
				e.currentLine = member.Token.Line
				decorated, err := e.applyCallableFunctionDecorators(undecorated, member.Decorators, methodEnv)
				if err != nil {
					return err
				}
				decorated.OwnerClass = class
				store(decorated)
				return nil
			}); err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, fmt.Errorf("unsupported class member %T", member)
		}
	}
	if stmt.Destructor != nil {
		dtor := stmt.Destructor
		methodTypeParams := append(typeParameterNames(dtor.Generics), classTypeParams...)
		fn := runtime.Function{Name: "~" + dtor.Name.Value, Doc: dtor.Doc, TypeParameters: methodTypeParams, TypeParamConstraints: mergeTypeParamConstraints(typeParamConstraints(dtor.Generics), classTypeParamConstraints), Parameters: e.resolveParameters(dtor.Parameters, env), ReturnType: e.resolveTypeRef(dtor.ReturnType, env), Body: dtor.Body, Env: env.MarkShared(), Decorators: dtor.Decorators, Target: "method", Async: dtor.Async, IsGenerator: false, ForwardThis: true}
		fn.DefinitionPath = e.currentDebugPath()
		fn.DefinitionModule, fn.DefinitionLine, fn.DefinitionColumn = e.currentModule, dtor.Token.Line, dtor.Token.Column
		fn.ClassTypeParameters = classTypeParams
		undecorated := fn
		fn.DecoratorOriginal = true
		fn.OwnerClass = class
		class.Destructor = &fn
		if len(dtor.Decorators) > 0 {
			decorate := func() error {
				e.currentLine = dtor.Token.Line
				decorated, err := e.applyCallableFunctionDecorators(undecorated, dtor.Decorators, env)
				if err != nil {
					return err
				}
				decorated.OwnerClass = class
				class.Destructor = &decorated
				return nil
			}
			if dtorEffectAt < 0 {
				dtorEffectAt = len(effects)
			}
			effects = append(effects[:dtorEffectAt], append([]func() error{decorate}, effects[dtorEffectAt:]...)...)
		}
	}
	for _, iface := range class.Implements {
		if err := validateInterfaceImplementation(class, iface); err != nil {
			return nil, nil, err
		}
	}
	return class, effects, nil
}

func (e *Evaluator) clauseTypeArguments(ref *ast.TypeRef, classParams []string, env *runtime.Environment) []string {
	written := ref.Arguments
	if len(written) == 0 {
		if target := e.resolveTypeRef(ref, env); target != nil && target.Operator == "" {
			written = target.Arguments
		}
	}
	if len(written) == 0 {
		return nil
	}
	args := make([]string, 0, len(written))
	for _, arg := range written {
		resolved := typealias.Expand(arg, func(name string) (string, bool) {
			for _, param := range classParams {
				if strings.EqualFold(param, name) {
					return "", false
				}
			}
			ref := typealias.Qualified(e.resolveTypeRef(&ast.TypeRef{Name: name}, env))
			return ref.String(), ref.String() != name
		})
		args = append(args, resolved.String())
	}
	return args
}

func (e *Evaluator) resolveTypeValue(ref *ast.TypeRef, env *runtime.Environment) (runtime.Value, bool, error) {
	if ref == nil || ref.Operator != "" {
		return nil, false, nil
	}
	if moduleName, exportName, ok := strings.Cut(ref.Name, "."); ok {
		moduleValue, exists := env.Get(moduleName)
		if !exists {
			return nil, false, nil
		}
		module, ok := moduleValue.(*runtime.Module)
		if !ok {
			return nil, false, fmt.Errorf("%s is not a module", moduleName)
		}
		if value, exists := module.Exports[exportName]; exists {
			return value, true, nil
		}
		value, aliased := e.resolveAliasedTypeValue(ref, env)
		return value, aliased, nil
	}
	if value, ok := env.Get(ref.Name); ok {
		return value, true, nil
	}
	value, aliased := e.resolveAliasedTypeValue(ref, env)
	return value, aliased, nil
}

func isErrorDerived(class *runtime.Class) bool {
	for c := class; c != nil; c = c.Parent {
		if isBuiltinErrorClass(c.Name) {
			return true
		}
	}
	return false
}

// newClassInstance starts an instance; one of a user error class carries its error state.
func newClassInstance(class *runtime.Class) *runtime.Instance {
	instance := runtime.NewInstance(class, map[string]runtime.Value{})
	if isErrorDerived(class) {
		instance.Err = &runtime.Error{Class: class.Name, Parents: declaredErrorParents(class), Declared: true, Module: class.DefinitionModule}
	}
	return instance
}

func (e *Evaluator) instantiateClass(class *runtime.Class, args []runtime.Value) (runtime.Value, error) {
	return e.instantiateClassWithBindings(class, args, nil)
}

func (e *Evaluator) instantiateClassWithBindings(class *runtime.Class, args []runtime.Value, bindings map[string]string) (runtime.Value, error) {
	if reason, abstract := classAbstractnessReason(class); abstract {
		return nil, thrownError{value: e.withTrace(runtime.Error{Class: "RuntimeError", Message: reason, Parents: []string{"RuntimeError", "Error"}})}
	}
	if runtime.IsBuiltinErrorClassValue(class) {
		return newErrorValue(class.Name, args)
	}
	instance := newClassInstance(class)
	if len(bindings) > 0 {
		instance.TypeBindings = make(map[string]string, len(bindings))
		for k, v := range bindings {
			instance.TypeBindings[k] = v
		}
		runtime.ResolveInheritedTypeBindings(instance)
	}
	if err := e.initializeFields(instance, class); err != nil {
		return nil, err
	}
	if len(class.Constructors) > 0 {
		constructor, err := selectOverload(class.Name, class.Constructors, args)
		if err != nil {
			if strings.HasPrefix(err.Error(), "no matching overload") {
				err = singleOverloadMismatch(class.Constructors, args, instance, err)
			}
			return nil, err
		}
		if len(bindings) > 0 {
			bound := constructor
			bound.TypeBindings = mergeStringMaps(constructor.TypeBindings, instance.TypeBindings)
			if err := functionArgumentsMatchError(bound, args, nil); err != nil {
				return nil, err
			}
		}
		if err := e.applyAutoParentConstructor(instance, constructor); err != nil {
			return nil, err
		}
		if _, err := e.applyFunctionWithThis(constructor, args, instance); err != nil {
			return nil, err
		}
	} else if instance.Err != nil {
		message, given, err := runtime.ErrorMessageArg(class.Name, args)
		if err != nil {
			return nil, err
		}
		if err := e.constructInherited(instance, class.Parent); err != nil {
			return nil, err
		}
		if given {
			instance.SetErrorMessage(message.Value)
		}
	} else if len(args) != 0 {
		return nil, fmt.Errorf("%s constructor expects no arguments", class.Name)
	} else if err := e.constructInherited(instance, class.Parent); err != nil {
		return nil, err
	}
	if err := e.checkClassTypeParamConstraints(class, instance.TypeBindings); err != nil {
		return nil, err
	}
	if runtime.FreezesInstances(class) {
		instance.Frozen = true
	}
	for _, f := range class.ImmutableFields {
		instance.LockField(f)
	}
	if class.Destructor != nil {
		e.destructibleInstances = append(e.destructibleInstances, instance)
	}
	return instance, nil
}

// callPassesArguments reports whether a call passes any argument once its spreads are expanded.
func (e *Evaluator) callPassesArguments(call *ast.CallExpression, env *runtime.Environment) (bool, error) {
	spread := false
	for _, arg := range call.Arguments {
		spread = spread || arg.Spread
	}
	if !spread {
		return len(call.Arguments) != 0, nil
	}
	detailed, err := e.evalDetailedCallArguments(call, env)
	return len(detailed) != 0, err
}

// errorMessageCallArgs evaluates a call's arguments to an error class without its own constructor, which takes only the optional message.
func (e *Evaluator) errorMessageCallArgs(class string, call *ast.CallExpression, env *runtime.Environment) ([]runtime.Value, error) {
	detailed, err := e.evalDetailedCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	args := make([]runtime.Value, len(detailed))
	names := make([]string, len(detailed))
	for i, arg := range detailed {
		args[i], names[i] = arg.value, arg.name
	}
	if err := runtime.ErrorMessageNames(class, names); err != nil {
		return nil, err
	}
	return args, nil
}

// registerGlobalClass adds a class to the cross-module registry so
// reflect.class(name) can find it from any module. Idempotent: classes
// re-imported across modules just overwrite the entry with the same
// pointer (Geblang class identity is global by name).
func (e *Evaluator) registerGlobalClass(class *runtime.Class) {
	if class == nil || class.Name == "" {
		return
	}
	e.globalClasses[class.Name] = class
	key := class.DefinitionModule + "." + class.Name
	if _, seen := e.moduleClasses[key]; !seen {
		e.classOrder = append(e.classOrder, class)
		modules := append(e.classModulesByName[class.Name], class.DefinitionModule)
		sort.Strings(modules)
		e.classModulesByName[class.Name] = modules
	}
	e.moduleClasses[key] = class
}

func (e *Evaluator) registerGlobalInterface(iface *runtime.Interface) {
	if iface == nil || iface.Name == "" {
		return
	}
	key := iface.Module + "." + iface.Name
	if _, seen := e.moduleInterfaces[key]; !seen {
		modules := append(e.interfaceModulesByName[iface.Name], iface.Module)
		sort.Strings(modules)
		ensureMap(&e.interfaceModulesByName)[iface.Name] = modules
	}
	ensureMap(&e.moduleInterfaces)[key] = iface
}

// bareInterface resolves an interface by bare name the way bareClass resolves a class.
func (e *Evaluator) bareInterface(name string) (*runtime.Interface, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if modules := cur.interfaceModulesByName[name]; len(modules) > 0 {
			iface, ok := cur.moduleInterfaces[modules[0]+"."+name]
			return iface, ok
		}
	}
	return nil, false
}

func (e *Evaluator) interfaceInModule(module, name string) (*runtime.Interface, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if iface, ok := cur.moduleInterfaces[module+"."+name]; ok {
			return iface, true
		}
	}
	return nil, false
}

func (e *Evaluator) registerGlobalEnum(enum *runtime.EnumDef) {
	key := enum.Module + "." + enum.Name
	if _, seen := e.moduleEnums[key]; !seen {
		modules := append(e.enumModulesByName[enum.Name], enum.Module)
		sort.Strings(modules)
		ensureMap(&e.enumModulesByName)[enum.Name] = modules
	}
	ensureMap(&e.moduleEnums)[key] = enum
}

func (e *Evaluator) bareEnum(name string) (*runtime.EnumDef, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if modules := cur.enumModulesByName[name]; len(modules) > 0 {
			enum, ok := cur.moduleEnums[modules[0]+"."+name]
			return enum, ok
		}
	}
	return nil, false
}

// bareClass resolves a class by bare name: the entry script, then other modules in alphabetical order, matching the VM loader.
func (e *Evaluator) bareClass(name string) (*runtime.Class, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if modules := cur.classModulesByName[name]; len(modules) > 0 {
			class, ok := cur.moduleClasses[modules[0]+"."+name]
			return class, ok
		}
	}
	return nil, false
}

// registerExportedFunction records a module's exported top-level functions for cross-module reflect.function name lookup.
func (e *Evaluator) registerExportedFunction(stmt ast.Statement, env *runtime.Environment) {
	exp, ok := stmt.(*ast.ExportStatement)
	if !ok || e.currentModule == "" {
		return
	}
	fnStmt, ok := exp.Statement.(*ast.FunctionStatement)
	if !ok || fnStmt.Name == nil {
		return
	}
	value, found := env.Get(fnStmt.Name.Value)
	if !found {
		return
	}
	switch value.(type) {
	case runtime.Function, runtime.OverloadedFunction:
		byModule := e.exportedFunctions[fnStmt.Name.Value]
		if byModule == nil {
			byModule = map[string]runtime.Value{}
			e.exportedFunctions[fnStmt.Name.Value] = byModule
		}
		byModule[e.currentModule] = value
	}
}

// bareExportedFunction resolves an exported function by bare name: when several modules export it, the alphabetically first module wins, matching the VM loader.
func (e *Evaluator) bareExportedFunction(name string) (runtime.Value, bool) {
	byModule := e.exportedFunctions[name]
	first, found := "", false
	for module := range byModule {
		if !found || module < first {
			first, found = module, true
		}
	}
	if !found {
		return nil, false
	}
	return byModule[first], true
}

// errorParentChain returns the parent class name list (immediate parent
// first) for an error-derived class, used when constructing a
// runtime.Error value so cross-module `instanceof` / typed-parameter
// matching can walk the chain without re-reading the evaluator state.
func declaredErrorParents(class *runtime.Class) []string {
	var parents []string
	for parent := class.Parent; parent != nil; parent = parent.Parent {
		parents = append(parents, parent.Name)
	}
	return parents
}

func (e *Evaluator) errorParentChain(className string) []string {
	var parents []string
	visited := map[string]bool{className: true}
	for parent := e.errorParent(className); parent != ""; parent = e.errorParent(parent) {
		if visited[parent] {
			break
		}
		visited[parent] = true
		parents = append(parents, parent)
	}
	return parents
}

func (e *Evaluator) instantiateClassFromCall(class *runtime.Class, call *ast.CallExpression, env *runtime.Environment, declared ...*ast.TypeRef) (runtime.Value, error) {
	// Declaration-annotation args validate like explicit call-site type args.
	if len(call.TypeArguments) == 0 && len(declared) > 0 && declared[0] != nil && declared[0] == e.declAnnotation {
		exp := declared[0]
		if exp.Operator == "" && len(exp.Arguments) > 0 && len(class.TypeParameters) > 0 && typeNamesEqual(exp.Name, class.Name) {
			resolved := make([]*ast.TypeRef, len(exp.Arguments))
			for i, a := range exp.Arguments {
				resolved[i] = a
				if a != nil && a.Operator == "" && a.Name != "" {
					if bound, ok := env.GetTypeBinding(a.Name); ok && bound != "" {
						resolved[i] = &ast.TypeRef{Token: a.Token, Name: bound, Nullable: a.Nullable}
						if ref := boundTypeRefOrNil(bound); ref != nil {
							resolved[i] = typealias.ApplyReferenceModifiers(cloneTypeRef(ref), &ast.TypeRef{Nullable: a.Nullable})
						}
					}
				}
			}
			copied := *call
			copied.TypeArguments = resolved
			call = &copied
		}
	}
	if reason, abstract := classAbstractnessReason(class); abstract {
		return nil, thrownError{value: e.withTrace(runtime.Error{Class: "RuntimeError", Message: reason, Parents: []string{"RuntimeError", "Error"}})}
	}
	if isErrorDerived(class) && len(class.Constructors) == 0 {
		args, err := e.errorMessageCallArgs(class.Name, call, env)
		if err != nil {
			return nil, err
		}
		return e.instantiateClassWithBindings(class, args, nil)
	}
	instance := newClassInstance(class)
	// Pre-populate type bindings from the call site's explicit type arguments
	// (e.g. `Repository<Dog>(...)`); failing that, fall back to the declared
	// LHS annotation (e.g. `Box<int> b = Box(...)`). Either path takes
	// priority over inference from constructor args, which fills in any
	// remaining bindings further down.
	// A type-arg name that is itself a bound generic param (an enclosing
	// generic function's T) resolves to the call site's concrete binding.
	resolveArgName := func(arg *ast.TypeRef) (string, bool) {
		name := arg.Name
		if bound, ok := env.GetTypeBinding(name); ok && bound != "" && !arg.Nullable && !arg.ListAlias && len(arg.Arguments) == 0 {
			return bound, true
		}
		resolved := runtime.ExpandListAliasRef(typealias.Qualified(substituteEnvBindings(e.resolveTypeRef(arg, env), env)))
		return resolved.String(), len(arg.Arguments) > 0 || arg.ListAlias || !e.typeParamInScope(name)
	}
	if len(call.TypeArguments) > 0 && len(class.TypeParameters) > 0 {
		if instance.TypeBindings == nil {
			instance.TypeBindings = map[string]string{}
		}
		for i, arg := range call.TypeArguments {
			if i >= len(class.TypeParameters) {
				break
			}
			if arg != nil {
				if resolved, bound := resolveArgName(arg); bound {
					instance.TypeBindings[class.TypeParameters[i]] = resolved
				}
			}
		}
	} else if len(declared) > 0 && declared[0] != nil {
		exp := declared[0]
		if exp.Operator == "" && len(exp.Arguments) > 0 && len(class.TypeParameters) > 0 {
			if instance.TypeBindings == nil {
				instance.TypeBindings = map[string]string{}
			}
			for i, arg := range exp.Arguments {
				if i >= len(class.TypeParameters) {
					break
				}
				if arg != nil {
					if resolved, bound := resolveArgName(arg); bound {
						instance.TypeBindings[class.TypeParameters[i]] = resolved
					}
				}
			}
		}
	}
	runtime.ResolveInheritedTypeBindings(instance)
	if err := e.initializeFields(instance, class); err != nil {
		return nil, err
	}
	if len(class.Constructors) == 0 {
		if passes, err := e.callPassesArguments(call, env); err != nil {
			return nil, err
		} else if passes {
			return nil, fmt.Errorf("%s constructor expects no arguments", class.Name)
		}
		if err := e.constructInherited(instance, class.Parent); err != nil {
			return nil, err
		}
		if err := e.checkClassTypeParamConstraints(class, instance.TypeBindings); err != nil {
			return nil, err
		}
		if runtime.FreezesInstances(class) {
			instance.Frozen = true
		}
		for _, f := range class.ImmutableFields {
			instance.LockField(f)
		}
		if class.Destructor != nil {
			e.destructibleInstances = append(e.destructibleInstances, instance)
		}
		return instance, nil
	}
	if _, err := e.applyOverloadedFunction(class.Name, class.Constructors, call, env, instance, nil); err != nil {
		return nil, err
	}
	runtime.ResolveInheritedTypeBindings(instance)
	if err := e.checkClassTypeParamConstraints(class, instance.TypeBindings); err != nil {
		return nil, err
	}
	if runtime.FreezesInstances(class) {
		instance.Frozen = true
	}
	for _, f := range class.ImmutableFields {
		instance.LockField(f)
	}
	if class.Destructor != nil {
		e.destructibleInstances = append(e.destructibleInstances, instance)
	}
	return instance, nil
}

func (e *Evaluator) applyAutoParentConstructor(instance *runtime.Instance, constructor runtime.Function) error {
	if instance == nil || instance.Class == nil || instance.Class.Parent == nil {
		return nil
	}
	body := constructor.Body
	if constructor.OriginalBody != nil {
		body = constructor.OriginalBody
	}
	if evaluatorContainsParentConstructorCall(body) {
		return nil
	}
	// The implicit parent call belongs to the child constructor, so traces show its frame.
	name := constructor.Name
	if constructor.OwnerClass != nil {
		name = constructor.OwnerClass.Name + "." + name
	}
	path, module := constructor.DefinitionPath, constructor.DefinitionModule
	if path == "" {
		path = e.currentDebugPath()
	}
	if module == "" && constructor.OwnerClass != nil {
		module = constructor.OwnerClass.DefinitionModule
	}
	e.callStack = append(e.callStack, evalFrame{name: name, callLine: e.currentLine, path: path, module: module})
	defer e.popFunction()
	if constructor.Body != nil {
		e.currentLine = constructor.Body.Token.Line
	}
	parent := instance.Class.Parent
	if len(parent.Constructors) == 0 {
		return e.constructInherited(instance, parent.Parent)
	}
	parentConstructor, err := selectOverload(parent.Name, parent.Constructors, nil)
	if err != nil {
		return err
	}
	return e.runAncestorConstructor(instance, parent, parentConstructor)
}

// constructInherited runs the nearest constructor at or above class that takes no arguments; one requiring arguments is skipped.
func (e *Evaluator) constructInherited(instance *runtime.Instance, class *runtime.Class) error {
	for class != nil && len(class.Constructors) == 0 {
		if isBuiltinErrorClass(class.Name) {
			return nil
		}
		class = class.Parent
	}
	if class == nil {
		return nil
	}
	constructor, err := selectOverload(class.Name, class.Constructors, nil)
	if err != nil {
		return nil
	}
	return e.runAncestorConstructor(instance, class, constructor)
}

func (e *Evaluator) runAncestorConstructor(instance *runtime.Instance, parent *runtime.Class, parentConstructor runtime.Function) error {
	if err := e.applyAncestorAutoParent(instance, parent, parentConstructor); err != nil {
		return err
	}
	if _, err := e.applyFunctionWithThis(parentConstructor, nil, instance); err != nil {
		return err
	}
	for _, f := range parent.ImmutableFields {
		instance.LockField(f)
	}
	return nil
}

// applyAncestorAutoParent runs the automatic parent constructor of an ancestor's constructor on behalf of instance.
func (e *Evaluator) applyAncestorAutoParent(instance *runtime.Instance, ancestor *runtime.Class, constructor runtime.Function) error {
	if instance.LockedFields == nil {
		instance.LockedFields = map[string]bool{}
	}
	// Share LockedFields with the throwaway so grandparent locks land on the real instance.
	throwaway := runtime.NewInstance(ancestor, instance.SharedFieldMap())
	throwaway.LockedFields, throwaway.TypeBindings = instance.LockedFields, instance.TypeBindings
	return e.applyAutoParentConstructor(throwaway, constructor)
}

func evaluatorContainsParentConstructorCall(block *ast.BlockStatement) bool {
	if block == nil {
		return false
	}
	for _, stmt := range block.Statements {
		if evaluatorStatementContainsParentConstructorCall(stmt) {
			return true
		}
	}
	return false
}

func evaluatorStatementContainsParentConstructorCall(stmt ast.Statement) bool {
	switch stmt := stmt.(type) {
	case *ast.BlockStatement:
		return evaluatorContainsParentConstructorCall(stmt)
	case *ast.ExportStatement:
		return evaluatorStatementContainsParentConstructorCall(stmt.Statement)
	case *ast.DeclarationStatement:
		return evaluatorExpressionContainsParentConstructorCall(stmt.Value)
	case *ast.ExpressionStatement:
		return evaluatorExpressionContainsParentConstructorCall(stmt.Expression)
	case *ast.ReturnStatement:
		return evaluatorExpressionContainsParentConstructorCall(stmt.Value)
	case *ast.YieldStatement:
		return evaluatorExpressionContainsParentConstructorCall(stmt.Value)
	case *ast.SimpleStatement:
		return evaluatorExpressionContainsParentConstructorCall(stmt.Value)
	case *ast.IfStatement:
		if evaluatorExpressionContainsParentConstructorCall(stmt.Condition) || evaluatorContainsParentConstructorCall(stmt.Consequence) || evaluatorContainsParentConstructorCall(stmt.Alternative) {
			return true
		}
		for _, elseif := range stmt.ElseIfs {
			if evaluatorExpressionContainsParentConstructorCall(elseif.Condition) || evaluatorContainsParentConstructorCall(elseif.Body) {
				return true
			}
		}
	case *ast.WhileStatement:
		return evaluatorExpressionContainsParentConstructorCall(stmt.Condition) || evaluatorContainsParentConstructorCall(stmt.Body)
	case *ast.ForStatement:
		return evaluatorStatementContainsParentConstructorCall(stmt.Init) ||
			evaluatorExpressionContainsParentConstructorCall(stmt.Condition) ||
			evaluatorStatementContainsParentConstructorCall(stmt.Update) ||
			evaluatorExpressionContainsParentConstructorCall(stmt.Iterable) ||
			evaluatorExpressionContainsParentConstructorCall(stmt.Step) ||
			evaluatorContainsParentConstructorCall(stmt.Body)
	case *ast.MatchStatement:
		if evaluatorExpressionContainsParentConstructorCall(stmt.Expr) {
			return true
		}
		for _, matchCase := range stmt.Cases {
			if evaluatorExpressionContainsParentConstructorCall(matchCase.Pattern) ||
				evaluatorExpressionContainsParentConstructorCall(matchCase.Guard) ||
				evaluatorExpressionContainsParentConstructorCall(matchCase.Value) ||
				evaluatorContainsParentConstructorCall(matchCase.Body) {
				return true
			}
		}
	case *ast.TryStatement:
		if evaluatorContainsParentConstructorCall(stmt.Body) || evaluatorContainsParentConstructorCall(stmt.Finally) {
			return true
		}
		for _, catch := range stmt.Catches {
			if evaluatorContainsParentConstructorCall(catch.Body) {
				return true
			}
		}
	}
	return false
}

func evaluatorExpressionContainsParentConstructorCall(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case nil:
		return false
	case *ast.CallExpression:
		if ident, ok := expr.Callee.(*ast.Identifier); ok && ident.Value == "parent" {
			return true
		}
		if evaluatorExpressionContainsParentConstructorCall(expr.Callee) {
			return true
		}
		for _, arg := range expr.Arguments {
			if evaluatorExpressionContainsParentConstructorCall(arg.Value) {
				return true
			}
		}
	case *ast.PrefixExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Right)
	case *ast.PostfixExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Left)
	case *ast.InfixExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Left) || evaluatorExpressionContainsParentConstructorCall(expr.Right)
	case *ast.AssignmentExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Left) || evaluatorExpressionContainsParentConstructorCall(expr.Value)
	case *ast.SelectorExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Object)
	case *ast.IndexExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Left) || evaluatorExpressionContainsParentConstructorCall(expr.Index)
	case *ast.ListLiteral:
		for _, element := range expr.Elements {
			if evaluatorExpressionContainsParentConstructorCall(element) {
				return true
			}
		}
	case *ast.DictLiteral:
		for _, entry := range expr.Entries {
			if evaluatorExpressionContainsParentConstructorCall(entry.Key) || evaluatorExpressionContainsParentConstructorCall(entry.Value) {
				return true
			}
		}
	case *ast.SetLiteral:
		for _, element := range expr.Elements {
			if evaluatorExpressionContainsParentConstructorCall(element) {
				return true
			}
		}
	case *ast.RangeExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Start) ||
			evaluatorExpressionContainsParentConstructorCall(expr.End) ||
			evaluatorExpressionContainsParentConstructorCall(expr.Step)
	case *ast.FunctionLiteral:
		return false
	case *ast.MatchExpression:
		if evaluatorExpressionContainsParentConstructorCall(expr.Expr) {
			return true
		}
		for _, matchCase := range expr.Cases {
			if evaluatorExpressionContainsParentConstructorCall(matchCase.Pattern) ||
				evaluatorExpressionContainsParentConstructorCall(matchCase.Guard) ||
				evaluatorExpressionContainsParentConstructorCall(matchCase.Value) ||
				evaluatorContainsParentConstructorCall(matchCase.Body) {
				return true
			}
		}
	case *ast.SpreadExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Value)
	case *ast.AwaitExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Value)
	case *ast.CastExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Value)
	case *ast.TernaryExpression:
		return evaluatorExpressionContainsParentConstructorCall(expr.Condition) ||
			evaluatorExpressionContainsParentConstructorCall(expr.ThenExpr) ||
			evaluatorExpressionContainsParentConstructorCall(expr.ElseExpr)
	}
	return false
}

func hasImmutableFieldDecoratorEval(decorators []ast.Decorator) bool {
	for _, dec := range decorators {
		if dec.Name != nil && dec.Name.Value == "immutable" && len(dec.Arguments) == 0 {
			return true
		}
	}
	return false
}

func withoutImmutableDecoratorEval(decorators []ast.Decorator) []ast.Decorator {
	out := make([]ast.Decorator, 0, len(decorators))
	for _, dec := range decorators {
		if dec.Name != nil && dec.Name.Value == "immutable" && len(dec.Arguments) == 0 {
			continue
		}
		out = append(out, dec)
	}
	return out
}

func (e *Evaluator) applyFieldDecorators(class *runtime.Class, name string, value runtime.Value, env *runtime.Environment) (runtime.Value, error) {
	for c := class; c != nil; c = c.Parent {
		for _, field := range c.Fields {
			if !strings.EqualFold(field.Name, name) {
				continue
			}
			// Resolve in the declaring class's scope: the assignment may be in another module or shadow the name with a local.
			declEnv := c.Env
			if declEnv == nil {
				declEnv = env
			}
			return e.runFieldDecorators(field.Decorators, declEnv, value)
		}
	}
	return value, nil
}

// applyStaticFieldDecorators runs the write barrier of owner's static field name in owner's declaring scope.
func (e *Evaluator) applyStaticFieldDecorators(owner *runtime.Class, name string, value runtime.Value) (runtime.Value, error) {
	decorators := owner.StaticFieldDecorators[name]
	if len(decorators) == 0 || owner.Env == nil {
		return value, nil
	}
	return e.runFieldDecorators(decorators, owner.Env, value)
}

func (e *Evaluator) runFieldDecorators(decorators []ast.Decorator, declEnv *runtime.Environment, value runtime.Value) (runtime.Value, error) {
	for i := len(decorators) - 1; i >= 0; i-- {
		dec := decorators[i]
		if dec.Name == nil {
			continue
		}
		decoratorValue, found := declEnv.Get(dec.Name.Value)
		if !found && e.globalClasses != nil {
			if v, ok := envOrGlobalFunc(declEnv, dec.Name.Value); ok {
				decoratorValue = v
				found = true
			}
		}
		if !found {
			continue
		}
		callArgs := []runtime.Value{}
		for _, arg := range dec.Arguments {
			v, err := e.evalExpression(arg.Value, declEnv)
			if err != nil {
				return nil, fmt.Errorf("field decorator @%s: %w", dec.Name.Value, err)
			}
			callArgs = append(callArgs, v)
		}
		callArgs = append(callArgs, value)
		result, err := e.applyCallableNoCall(decoratorValue, callArgs)
		if err != nil {
			return nil, err
		}
		value = result
	}
	return value, nil
}

func envOrGlobalFunc(env *runtime.Environment, name string) (runtime.Value, bool) {
	if v, ok := env.Get(name); ok {
		return v, true
	}
	return nil, false
}

// Apply a callable runtime.Value to args without going through an
// AST CallExpression; used by field decorators which need to invoke
// the transform from inside an assignment path.
func (e *Evaluator) applyCallableNoCall(callee runtime.Value, args []runtime.Value) (runtime.Value, error) {
	switch fn := callee.(type) {
	case runtime.Function:
		return e.applyFunction(fn, args)
	case runtime.OverloadedFunction:
		for _, overload := range fn.Overloads {
			bound, ok := bindEvaluatedFunctionCallArguments(overload, evaluatedCallArgsFromValues(args))
			if !ok || !functionArgumentsMatch(overload, bound) {
				continue
			}
			return e.applyFunction(overload, bound)
		}
		return nil, fmt.Errorf("no matching overload for %s", fn.Name)
	}
	return nil, fmt.Errorf("decorator is not callable: %s", callee.TypeName())
}

func evaluatedCallArgsFromValues(args []runtime.Value) []evaluatedCallArg {
	result := make([]evaluatedCallArg, len(args))
	for i, v := range args {
		result[i] = evaluatedCallArg{value: v}
	}
	return result
}

func (e *Evaluator) initializeFields(instance *runtime.Instance, class *runtime.Class) error {
	if class.Parent != nil {
		if err := e.initializeFields(instance, class.Parent); err != nil {
			return err
		}
	}
	fieldEnv := runtime.NewLocalEnclosedEnvironment(class.Env)
	for name, typeName := range runtime.DeclaringClassBindings(instance, class) {
		fieldEnv.DefineTypeBinding(name, typeName)
	}
	for _, field := range class.Fields {
		value := runtime.Value(runtime.Null{})
		if field.Default != nil {
			evaluated, err := e.evalFieldDefault(instance, class, field, fieldEnv)
			if err != nil {
				return err
			}
			value = evaluated
			if len(field.Decorators) > 0 && class.Env != nil {
				if value, err = e.runFieldDecorators(field.Decorators, class.Env, value); err != nil {
					return err
				}
				value = widenFieldValue(instance, field.Name, value)
				if err := checkFieldWrite(instance, field.Name, value); err != nil {
					return err
				}
			}
		}
		instance.SetField(field.Name, value)
	}
	return nil
}

// evalFieldDefault runs a computed default in a frame named after its class so traces show the field line and the instantiation site.
func (e *Evaluator) evalFieldDefault(instance *runtime.Instance, class *runtime.Class, field runtime.Field, env *runtime.Environment) (runtime.Value, error) {
	if ast.IsConstantDefault(field.Default) {
		evaluated, err := e.evalExpressionWithExpectedType(field.Default, env, field.CheckType)
		if err != nil {
			return nil, err
		}
		evaluated = widenFieldValue(instance, field.Name, evaluated)
		return evaluated, checkFieldWrite(instance, field.Name, evaluated)
	}
	// The frame's function marks the class's type parameters as such, so an unbound one reads as any, as in a method.
	scope := &runtime.Function{Name: class.Name, TypeParameters: class.TypeParameters, ClassTypeParameters: class.TypeParameters, OwnerClass: class, DefinitionModule: class.DefinitionModule, DefinitionPath: class.DefinitionPath}
	e.callStack = append(e.callStack, evalFrame{name: class.Name, callLine: e.currentLine, env: env, path: class.DefinitionPath, fn: scope})
	defer e.popFunction()
	e.currentLine = field.DefaultLine
	evaluated, err := e.evalExpressionWithExpectedType(field.Default, env, field.CheckType)
	if err != nil {
		return nil, err
	}
	evaluated = widenFieldValue(instance, field.Name, evaluated)
	if err := checkFieldWrite(instance, field.Name, evaluated); err != nil {
		var classified runtime.ClassifiedError
		if errors.As(err, &classified) {
			return nil, thrownError{value: e.withTrace(runtime.Error{Class: classified.Class, Message: classified.Message})}
		}
		return nil, err
	}
	return evaluated, nil
}

func lookupMethod(class *runtime.Class, name string) (runtime.Function, bool) {
	methods := lookupMethodOverloads(class, name)
	if len(methods) == 0 {
		return runtime.Function{}, false
	}
	return methods[0], true
}

// lookupMethodFor picks the overload of a dunder that accepts args; with no match it returns the first declaration so the call reports the usual argument error.
func lookupMethodFor(class *runtime.Class, name string, args []runtime.Value) (runtime.Function, bool) {
	methods := lookupMethodOverloads(class, name)
	if len(methods) == 0 {
		return runtime.Function{}, false
	}
	if len(methods) > 1 {
		if selected, err := selectOverload(name, methods, args); err == nil {
			return selected, true
		}
	}
	return methods[0], true
}

func lookupMethodOverloads(class *runtime.Class, name string) []runtime.Function {
	var methods []runtime.Function
	seen := map[string]bool{}
	for current := class; current != nil; current = current.Parent {
		overloads, ok := current.Methods[strings.ToLower(name)]
		if !ok {
			continue
		}
		for _, method := range overloads {
			key := functionParameterSignatureKey(method)
			if seen[key] {
				continue
			}
			seen[key] = true
			methods = append(methods, method)
		}
	}
	return methods
}

// functionParameterSignatureKey identifies an overload by its parameter
// types, so an override replaces the parent method it matches. Class and
// interface names resolve through the function's own environment: a
// subclass in another module that writes `eg.State` overrides a parent
// method that wrote `State`.
func functionParameterSignatureKey(fn runtime.Function) string {
	params, env := fn.Parameters, fn.Env
	if fn.OriginalEnv != nil {
		params, env = fn.OriginalParameters, fn.OriginalEnv
	}
	parts := make([]string, 0, len(params))
	for _, param := range params {
		parts = append(parts, canonicalTypeKey(param.Type, env))
	}
	return strings.Join(parts, ",")
}

func canonicalTypeKey(typ *ast.TypeRef, env *runtime.Environment) string {
	if typ == nil {
		return "any"
	}
	if typ.Operator != "" {
		return "(" + canonicalTypeKey(typ.Left, env) + " " + typ.Operator + " " + canonicalTypeKey(typ.Right, env) + ")"
	}
	var out strings.Builder
	if typ.Nullable {
		out.WriteByte('?')
	}
	out.WriteString(nominalTypeKey(typ.Name, env))
	if len(typ.Arguments) > 0 {
		args := make([]string, len(typ.Arguments))
		for i, arg := range typ.Arguments {
			args[i] = canonicalTypeKey(arg, env)
		}
		out.WriteString("<" + strings.Join(args, ",") + ">")
	}
	if typ.ListAlias {
		out.WriteString("[]")
	}
	return out.String()
}

// An unresolvable qualified name is an expanded alias target, already module-canonical.
func nominalTypeKey(name string, env *runtime.Environment) string {
	if env != nil {
		var value runtime.Value
		if prefix, member, qualified := cutLastDot(name); qualified {
			if moduleValue, ok := env.Get(prefix); ok {
				if module, ok := moduleValue.(*runtime.Module); ok {
					value = module.Exports[member]
				}
			}
		} else if v, ok := env.Get(name); ok {
			value = v
		}
		switch nominal := value.(type) {
		case *runtime.Class:
			if nominal.DefinitionModule != "" {
				return "type:" + nominal.DefinitionModule + "." + nominal.Name
			}
			return fmt.Sprintf("class@%p", nominal)
		case *runtime.Interface:
			if nominal.Module != "" {
				return "type:" + nominal.Module + "." + nominal.Name
			}
			return fmt.Sprintf("interface@%p", nominal)
		}
	}
	if _, _, qualified := cutLastDot(name); qualified {
		return "type:" + name
	}
	return strings.ToLower(name)
}

func lookupStaticMethod(class *runtime.Class, name string) (runtime.Function, bool) {
	methods := lookupStaticMethodOverloads(class, name)
	if len(methods) == 0 {
		return runtime.Function{}, false
	}
	return methods[0], true
}

func lookupStaticMethodOverloads(class *runtime.Class, name string) []runtime.Function {
	var methods []runtime.Function
	seen := map[string]bool{}
	for current := class; current != nil; current = current.Parent {
		for _, method := range current.StaticMethods[strings.ToLower(name)] {
			key := functionParameterSignatureKey(method)
			if !seen[key] {
				seen[key] = true
				methods = append(methods, method)
			}
		}
	}
	return methods
}

// staticViaInstanceError names a static member reached through an instance of class, or returns nil.
func staticViaInstanceError(class *runtime.Class, name string, write bool) error {
	if _, ok := lookupStaticValue(class, name); ok {
		return errors.New(native.StaticViaInstanceMessage(class.Name, name, true, write))
	}
	if len(lookupStaticMethodOverloads(class, name)) > 0 {
		return errors.New(native.StaticViaInstanceMessage(class.Name, name, false, write))
	}
	return nil
}

func lookupStaticValue(class *runtime.Class, name string) (runtime.Value, bool) {
	for current := class; current != nil; current = current.Parent {
		value, ok := current.StaticValue(name)
		if ok {
			return value, true
		}
	}
	return nil, false
}

func classImplementsInterface(class *runtime.Class, name string) bool {
	return runtime.ClassImplementsInterface(class, name)
}

func interfaceMatches(iface *runtime.Interface, name string) bool {
	return runtime.InterfaceMatches(iface, name)
}

func validateInterfaceImplementation(class *runtime.Class, iface *runtime.Interface) error {
	for _, parent := range iface.Parents {
		if err := validateInterfaceImplementation(class, parent); err != nil {
			return err
		}
	}
	for _, sig := range iface.Methods {
		methods := lookupMethodOverloads(class, sig.Name.Value)
		found := false
		for _, method := range methods {
			if len(method.Parameters) == len(sig.Parameters) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("class %s implements %s but is missing compatible method %s", class.Name, iface.Name, sig.Name.Value)
		}
	}
	return nil
}

func (e *Evaluator) resolveTypeRef(ref *ast.TypeRef, env *runtime.Environment) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := cloneTypeRef(ref)
	if out.Operator != "" {
		out.Left = e.resolveTypeRef(out.Left, env)
		out.Right = e.resolveTypeRef(out.Right, env)
		return out
	}
	if out.Signature {
		return out.WithSignatureMapped(func(t *ast.TypeRef) *ast.TypeRef { return e.resolveTypeRef(t, env) })
	}
	resolved, ok := env.GetTypeAlias(out.Name)
	if !ok {
		if target, exported := e.exportedTypeAlias(out.Name, env); exported {
			resolved, ok = e.resolveTypeRef(target, env), true
		} else if ambient := e.ambientTypes[e.currentModule]; ambient != nil {
			if target, found := ambient(out.Name); found {
				if _, bound := env.Get(out.Name); !bound {
					resolved, ok = e.resolveTypeRef(&ast.TypeRef{Token: out.Token, Name: target}, env), true
				}
			}
		}
	}
	if ok {
		alias := cloneTypeRef(resolved)
		if len(alias.Arguments) == 0 && len(out.Arguments) > 0 && alias.Operator == "" {
			alias.Arguments = make([]*ast.TypeRef, len(out.Arguments))
			for i, arg := range out.Arguments {
				alias.Arguments[i] = e.resolveTypeRef(arg, env)
			}
		}
		return typealias.ApplyReferenceModifiers(alias, out)
	}
	for i, arg := range out.Arguments {
		out.Arguments[i] = e.resolveTypeRef(arg, env)
	}
	if dot := strings.LastIndexByte(out.Name, '.'); dot > 0 {
		if module := e.moduleForPrefix(out.Name[:dot], env); module != nil {
			out.ResolvedModule = module.Canonical
		} else if canonical, imported := e.importNames[out.Name[:dot]]; imported {
			out.ResolvedModule = canonical
		}
	}
	var nominalValue runtime.Value
	if prefix, member, qualified := cutLastDot(out.Name); qualified {
		if value, ok := env.Get(prefix); ok {
			if module, ok := value.(*runtime.Module); ok {
				nominalValue = module.Exports[member]
			}
		}
		if nominalValue == nil {
			if module := e.moduleForPrefix(prefix, env); module != nil {
				nominalValue = module.Exports[member]
			}
		}
	} else {
		nominalValue, _ = env.Get(out.Name)
	}
	if nominalValue == nil {
		if module, name, qualified := cutLastDot(out.Name); qualified {
			if class, found := e.classInModule(module, name); found {
				nominalValue = class
			}
		}
	}
	if value := nominalValue; value != nil {
		out.Supertypes = runtime.NominalSupertypes(value, out.Arguments)
		switch nominal := value.(type) {
		case *runtime.Class:
			out.CanonicalName = runtime.QualifiedTypeName(nominal.DeclaringModule(), nominal.Name)
		case *runtime.Interface:
			out.CanonicalName = runtime.QualifiedTypeName(nominal.Module, nominal.Name)
		case *runtime.EnumDef:
			out.CanonicalName = runtime.QualifiedTypeName(nominal.Module, nominal.Name)
		case runtime.Function:
			if result := typealias.Qualified(nominal.ReturnType); result != nil && result.Operator == "" && !runtime.IsBuiltinTypeName(result.Name) {
				out.CanonicalName = result.Name
			}
		}
	}
	if ref.CanonicalName != "" && out.CanonicalName != ref.CanonicalName {
		// A canonical binding names its type absolutely, not as this scope spells it.
		out.CanonicalName, out.Supertypes = ref.CanonicalName, nil
	}
	if out.CanonicalName == "" {
		if scope := e.typeNameScopes[e.currentModule]; scope != nil {
			canonical := scope(out)
			if canonical.Name != out.Name {
				out.CanonicalName = canonical.Name
			} else if declared := e.typeDeclarations[e.currentModule]; declared != nil && declared(out.Name) {
				// An entry script's types have no module prefix, so a later declaration still needs its identity pinned.
				out.CanonicalName = out.Name
			}
		}
	}
	return out
}

func (e *Evaluator) resolveParameters(params []ast.Parameter, env *runtime.Environment) []ast.Parameter {
	out := make([]ast.Parameter, len(params))
	for i, param := range params {
		out[i] = param
		out[i].Type = e.resolveTypeRef(param.Type, env)
	}
	return out
}

func (e *Evaluator) resolveFunctionSignatures(sigs []*ast.FunctionSignature, env *runtime.Environment) []*ast.FunctionSignature {
	out := make([]*ast.FunctionSignature, len(sigs))
	for i, sig := range sigs {
		copied := *sig
		copied.Parameters = e.resolveParameters(sig.Parameters, env)
		copied.ReturnType = e.resolveTypeRef(sig.ReturnType, env)
		out[i] = &copied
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

func typeParameterNames(params []*ast.TypeParam) []string {
	names := make([]string, 0, len(params))
	for _, param := range params {
		if param != nil && param.Name != nil {
			names = append(names, param.Name.Value)
		}
	}
	return names
}

func typeParamConstraints(params []*ast.TypeParam) map[string]*ast.TypeRef {
	if len(params) == 0 {
		return nil
	}
	var m map[string]*ast.TypeRef
	for _, param := range params {
		if param != nil && param.Name != nil && param.Constraint != nil {
			if m == nil {
				m = map[string]*ast.TypeRef{}
			}
			m[param.Name.Value] = param.Constraint
		}
	}
	return m
}

func mergeTypeParamConstraints(maps ...map[string]*ast.TypeRef) map[string]*ast.TypeRef {
	var out map[string]*ast.TypeRef
	for _, constraints := range maps {
		for name, constraint := range constraints {
			if out == nil {
				out = map[string]*ast.TypeRef{}
			}
			out[name] = constraint
		}
	}
	return out
}

// classAbstractnessReason reports whether `class` cannot be
// instantiated directly. A class is abstract when it carries the
// @abstract class-level decorator, or any method declared on it or
// an ancestor carries @abstract and no more-derived class provides
// a concrete override.
func classAbstractnessReason(class *runtime.Class) (string, bool) {
	if class == nil {
		return "", false
	}
	if hasDecorator(class.Decorators, "abstract") {
		return "cannot instantiate abstract class " + class.Name, true
	}
	overridden := map[string]bool{}
	abstractDecl := map[string]string{}
	walk := func(c *runtime.Class) {
		for methodName, overloads := range c.Methods {
			isAbstract := false
			for _, fn := range overloads {
				if hasDecorator(fn.Decorators, "abstract") {
					isAbstract = true
					break
				}
			}
			if isAbstract {
				if !overridden[methodName] {
					if _, seen := abstractDecl[methodName]; !seen {
						abstractDecl[methodName] = c.Name
					}
				}
			} else {
				overridden[methodName] = true
				delete(abstractDecl, methodName)
			}
		}
	}
	walk(class)
	for c := class.Parent; c != nil; c = c.Parent {
		walk(c)
	}
	if len(abstractDecl) == 0 {
		return "", false
	}
	var sample, sampleClass string
	for name, owner := range abstractDecl {
		if sample == "" || name < sample {
			sample = name
			sampleClass = owner
		}
	}
	return "cannot instantiate " + class.Name + ": abstract method " + sampleClass + "." + sample + " is not implemented", true
}

// decoratorCallError prefixes a decorator failure while keeping the cause's error class.
func decoratorCallError(cause error, prefix string) error {
	if isExitError(cause) {
		return cause
	}
	class, message := "RuntimeError", cause.Error()
	var classified runtime.ClassifiedError
	var thrown thrownError
	switch {
	case errors.As(cause, &classified):
		class, message = classified.Class, classified.Message
	case errors.As(cause, &thrown):
		class, message = thrown.value.Class, thrown.value.Message
	}
	return runtime.ClassifiedError{Class: class, Message: prefix + message}
}

// mostDerivedOverload breaks a tie among applicable methods in favour of the one declared on the most-derived class; -1 when that leaves no single winner.
func mostDerivedOverload(matches []runtime.Function) int {
	if len(matches) < 2 {
		return -1
	}
	pick, best, tied := -1, -1, false
	for i, fn := range matches {
		if fn.OwnerClass == nil {
			return -1
		}
		depth := 0
		for c := fn.OwnerClass.Parent; c != nil; c = c.Parent {
			depth++
		}
		switch {
		case depth > best:
			pick, best, tied = i, depth, false
		case depth == best:
			tied = true
		}
	}
	if tied {
		return -1
	}
	return pick
}
