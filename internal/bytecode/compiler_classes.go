package bytecode

import (
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"geblang/internal/token"
	"slices"
	"sort"
	"strings"
)

// declaredTypeName is a parameter type as written in source, matching the evaluator's reflection.
func (c *Compiler) declaredTypeName(typ *ast.TypeRef) string {
	if typ == nil {
		return "any"
	}
	return c.expandRecordedTypeAlias(c.resolveTypeRef(typ).String())
}

func reflectFunctionMetadataFromStatement(c *Compiler, stmt *ast.FunctionStatement, target string, overload int64) (runtime.FunctionMetadata, error) {
	parameters := make([]runtime.ParameterMetadata, 0, len(stmt.Parameters))
	for _, param := range stmt.Parameters {
		name := ""
		if param.Name != nil {
			name = param.Name.Value
		}
		paramDecs, err := c.decoratorsMetadata(param.Decorators, "parameter", 0)
		if err != nil {
			return runtime.FunctionMetadata{}, err
		}
		parameters = append(parameters, runtime.ParameterMetadata{
			Name:       name,
			Type:       c.declaredTypeName(param.Type),
			Variadic:   param.Variadic,
			HasDefault: param.Default != nil,
			Decorators: paramDecs,
		})
	}
	dec, err := c.decoratorsMetadata(stmt.Decorators, target, overload)
	if err != nil {
		return runtime.FunctionMetadata{}, err
	}
	return runtime.FunctionMetadata{
		Name:       stmt.Name.Value,
		Target:     target,
		Doc:        stmt.Doc,
		Parameters: parameters,
		ReturnType: c.reflectReturnTypeName(stmt.ReturnType),
		Async:      stmt.Async,
		Variadic:   len(stmt.Parameters) > 0 && stmt.Parameters[len(stmt.Parameters)-1].Variadic,
		Decorators: dec,
		DefLine:    int64(stmt.Token.Line),
		DefColumn:  int64(stmt.Token.Column),
	}, nil
}

func reflectFunctionMetadataFromSignature(c *Compiler, sig *ast.FunctionSignature) runtime.FunctionMetadata {
	parameters := make([]runtime.ParameterMetadata, 0, len(sig.Parameters))
	for _, param := range sig.Parameters {
		name := ""
		if param.Name != nil {
			name = param.Name.Value
		}
		paramDecs, _ := c.decoratorsMetadata(param.Decorators, "parameter", 0)
		parameters = append(parameters, runtime.ParameterMetadata{
			Name:       name,
			Type:       c.declaredTypeName(param.Type),
			Variadic:   param.Variadic,
			HasDefault: param.Default != nil,
			Decorators: paramDecs,
		})
	}
	name := ""
	if sig.Name != nil {
		name = sig.Name.Value
	}
	return runtime.FunctionMetadata{
		Name:       name,
		Target:     "interfaceMethod",
		Doc:        sig.Doc,
		Parameters: parameters,
		ReturnType: c.reflectReturnTypeName(sig.ReturnType),
		Variadic:   len(sig.Parameters) > 0 && sig.Parameters[len(sig.Parameters)-1].Variadic,
	}
}

func reflectClassMetadataFromStatement(stmt *ast.ClassStatement) *runtime.ClassMetadata {
	metadata := &runtime.ClassMetadata{
		Name:      stmt.Name.Value,
		Doc:       stmt.Doc,
		DefLine:   int64(stmt.Token.Line),
		DefColumn: int64(stmt.Token.Column),
	}
	if stmt.Extends != nil {
		metadata.Parent = stmt.Extends.Name
	}
	for _, iface := range stmt.Implements {
		metadata.Interfaces = append(metadata.Interfaces, iface.Name)
	}
	methods := map[string]string{}
	staticMethods := map[string]string{}
	for _, member := range stmt.Members {
		switch member := member.(type) {
		case *ast.DeclarationStatement:
			if member.Name != nil && !strings.HasPrefix(member.Kind, "static ") {
				metadata.Fields = append(metadata.Fields, member.Name.Value)
			}
		case *ast.FunctionStatement:
			if member.Name == nil {
				continue
			}
			// A function whose name matches the class name is the
			// constructor - exposed via reflect.constructors rather
			// than reflect.methods. Matches the evaluator and avoids
			// the previous divergence where the VM included the
			// constructor in the methods list.
			if member.Name.Value == stmt.Name.Value {
				continue
			}
			key := strings.ToLower(member.Name.Value)
			if member.Static {
				staticMethods[key] = member.Name.Value
			} else {
				methods[key] = member.Name.Value
			}
		}
	}
	metadata.Methods = sortedMapValues(methods)
	metadata.StaticMethods = sortedMapValues(staticMethods)
	sort.Strings(metadata.Fields)
	sort.Strings(metadata.Interfaces)
	return metadata
}

func sortedMapValues(values map[string]string) []string {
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

func appendReflectFunctionTarget(target runtime.DecoratorTarget, fn runtime.FunctionMetadata) runtime.DecoratorTarget {
	if target.Target == "" {
		target.Target = fn.Target
	}
	if target.Function == nil {
		copied := fn
		target.Function = &copied
	} else {
		target.Function.Decorators = append(target.Function.Decorators, fn.Decorators...)
		// An overload set has no single declaration to point at.
		target.Function.DefLine, target.Function.DefColumn = 0, 0
	}
	target.Decorators = append(target.Decorators, fn.Decorators...)
	return target
}

func reflectFunctionTargetOverloadCount(target runtime.DecoratorTarget) int {
	maxOverload := int64(-1)
	for _, decorator := range target.Decorators {
		if decorator.Overload > maxOverload {
			maxOverload = decorator.Overload
		}
	}
	return int(maxOverload + 1)
}

func (c *Compiler) declareNativeInterfacesForImport(path []string) {
	if len(path) != 1 {
		return
	}
	switch path[0] {
	case "log":
		c.declareNativeInterface("log.LogInterface", []runtime.FunctionMetadata{
			{
				Name:   "handle",
				Target: "interfaceMethod",
				Parameters: []runtime.ParameterMetadata{
					{Name: "level"},
					{Name: "message"},
					{Name: "fields"},
				},
			},
		})
	}
}

func (c *Compiler) declareNativeInterface(name string, methods []runtime.FunctionMetadata) {
	index := c.declareInterface(name)
	if index < 0 || int(index) >= len(c.chunk.Interfaces) {
		return
	}
	iface := c.chunk.Interfaces[index]
	iface.Methods = append([]runtime.FunctionMetadata(nil), methods...)
	c.chunk.Interfaces[index] = iface
}

func (c *Compiler) compileClassStatement(stmt *ast.ClassStatement) error {
	index := c.declareClass(stmt.Name.Value)
	class := c.chunk.Classes[index]
	reserved := class
	class.Doc = stmt.Doc
	class.ParentIndex = -1
	class.DefLine = int64(stmt.Token.Line)
	class.DefColumn = int64(stmt.Token.Column)
	class.TypeParameters = typeParameterNames(stmt.Generics)
	class.TypeParamConstraintExprs = c.typeParamConstraintExprs(stmt.Generics)
	class.Methods = map[string][]int64{}
	class.StaticValues = map[string]int64{}
	class.StaticMethods = map[string][]int64{}
	class.ConstructorIndices = nil
	callableDecorators := make([]ast.Decorator, 0, len(stmt.Decorators))
	for _, dec := range stmt.Decorators {
		if dec.Name.Value == "immutable" && len(dec.Arguments) == 0 {
			class.Immutable = true
		} else {
			callableDecorators = append(callableDecorators, dec)
		}
	}
	classDec, err := c.decoratorsMetadata(callableDecorators, "class", 0)
	if err != nil {
		return err
	}
	class.Decorators = classDec
	if class.Immutable {
		if class.ReflectDecorators, err = c.decoratorsMetadata(stmt.Decorators, "class", 0); err != nil {
			return err
		}
	}
	class.MethodDecorators = map[string][]runtime.DecoratorMetadata{}
	class.StaticDecorators = map[string][]runtime.DecoratorMetadata{}
	if stmt.Extends != nil {
		class.ParentType = stmt.Extends.WrittenString()
		extends := c.nominalTypeRef(stmt.Extends)
		parentIndex, ok := c.classes[strings.ToLower(extends.Name)]
		if ok {
			class.ParentIndex = parentIndex
			class.ParentName = c.chunk.Classes[parentIndex].Name
		} else if qual, ok := c.fromImports[extends.Name]; ok {
			class.ParentName = qual
			class.WrittenParent = stmt.Extends.Name
		} else if isBuiltinErrorClass(extends.Name) || strings.Contains(extends.Name, ".") {
			// Canonical module prefix lets the VM find a cross-module parent through the loader.
			class.ParentName = c.resolveQualifiedClassName(extends.Name)
			class.WrittenParent = stmt.Extends.Name
		} else {
			return fmt.Errorf("bytecode compiler parent class %s is not declared", stmt.Extends.Name)
		}
		class.ParentArguments = c.clauseArguments(extends)
	}
	for _, written := range stmt.Implements {
		ifaceRef := c.nominalTypeRef(written)
		class.WrittenImplements = append(class.WrittenImplements, written.Name)
		class.ImplementsArguments = append(class.ImplementsArguments, c.clauseArguments(ifaceRef))
		if _, ok := c.interfaces[strings.ToLower(ifaceRef.Name)]; !ok {
			if strings.Contains(ifaceRef.Name, ".") {
				// Canonicalize the alias so module-exact instanceof agrees with the RHS's declaring module.
				class.Implements = append(class.Implements, c.resolveQualifiedClassName(ifaceRef.Name))
				continue
			} else if qual, ok := c.fromImports[ifaceRef.Name]; ok {
				class.Implements = append(class.Implements, qual)
				continue
			} else {
				return fmt.Errorf("bytecode compiler interface %s is not declared", written.Name)
			}
		}
		class.Implements = append(class.Implements, ifaceRef.Name)
	}
	members, err := c.interfaceMembers(stmt)
	if err != nil {
		return err
	}
	for _, member := range stmt.Members {
		if decl, ok := member.(*ast.DeclarationStatement); ok && !strings.HasPrefix(decl.Kind, "static") {
			class.OwnFieldCount++
		}
	}
	c.chunk.Classes[index] = withReservedMembers(class, reserved)
	c.classStack = append(c.classStack, index)
	defer func() {
		c.classStack = c.classStack[:len(c.classStack)-1]
	}()
	var effects []classEffect
	dtorNext := stmt.DestructorNext()
	dtorEffectAt := -1
	for _, member := range members {
		if dtorNext != nil && member == dtorNext {
			dtorEffectAt = len(effects)
		}
		switch member := member.(type) {
		case *ast.DeclarationStatement:
			if member.Kind == "static const" || member.Kind == "static let" {
				staticType := ""
				if member.Type != nil {
					staticType = c.expandRecordedTypeAlias(c.resolveTypeRef(member.Type).String())
					if class.StaticTypes == nil {
						class.StaticTypes = map[string]string{}
					}
					class.StaticTypes[member.Name.Value] = staticType
				}
				value := runtime.Value(runtime.Null{})
				if member.Value != nil {
					parsed, err := c.constantValueFromExpression(member.Value)
					if err != nil {
						effects = append(effects, classEffect{funcIndex: -1, static: member})
					} else {
						value = parsed
						if ast.IsIntegerLiteral(member.Value) {
							value = typedIntLiteralConstant(value, staticType)
						}
						if len(member.Decorators) > 0 {
							// A literal holds from definition; its decorators run in member order.
							effects = append(effects, classEffect{funcIndex: -1, static: member})
						}
					}
				}
				if len(member.Decorators) > 0 {
					if metas, err := c.decoratorsMetadata(member.Decorators, "field", 0); err == nil {
						if class.StaticFieldDecorators == nil {
							class.StaticFieldDecorators = map[string][]runtime.DecoratorMetadata{}
						}
						class.StaticFieldDecorators[member.Name.Value] = metas
					}
				}
				class.StaticValues[member.Name.Value] = int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, value)
				continue
			}
			if strings.HasPrefix(member.Kind, "static ") {
				return c.withStatementLocation(member, fmt.Errorf("bytecode compiler only supports static const and static let class declarations"))
			}
			class.FieldNames = append(class.FieldNames, member.Name.Value)
			fieldType := ""
			checkType := ""
			if member.Type != nil {
				fieldType = member.Type.WrittenString()
				checkType = c.expandRecordedTypeAlias(c.resolveTypeRef(member.Type).String())
			}
			class.FieldTypes = append(class.FieldTypes, fieldType)
			class.FieldCheckTypes = append(class.FieldCheckTypes, checkType)
			class.FieldDocs = append(class.FieldDocs, member.Doc)
			/* Field decorators ride alongside the field at compile time
			 * so reflect.fields can surface them at runtime without
			 * re-reading the AST. Frameworks consume them as
			 * metadata - they are never auto-executed on field
			 * access or assignment. */
			fieldDecs := member.Decorators
			if hasImmutableFieldDecorator(member.Decorators) {
				if member.Value != nil {
					return c.withStatementLocation(member, fmt.Errorf("@immutable field %q may not declare a default value", member.Name.Value))
				}
				class.ImmutableFields = append(class.ImmutableFields, member.Name.Value)
				fieldDecs = withoutImmutableDecorator(member.Decorators)
			}
			class.FieldDecorators = c.appendFieldDecorators(class.FieldDecorators, len(class.FieldNames)-1, fieldDecs)
			if member.Value == nil {
				class.FieldDefaults = append(class.FieldDefaults, -1)
				class.FieldDefaultFuncs = append(class.FieldDefaultFuncs, -1)
				continue
			}
			value, err := c.constantValueFromExpression(member.Value)
			if err != nil {
				funcIndex, err := c.compileFieldDefaultFunction(index, class.Name, len(class.FieldNames)-1, member, checkType)
				if err != nil {
					return c.withStatementLocation(member, err)
				}
				class.FieldDefaults = append(class.FieldDefaults, -1)
				class.FieldDefaultFuncs = append(class.FieldDefaultFuncs, funcIndex)
				continue
			}
			if ast.IsIntegerLiteral(member.Value) {
				value = typedIntLiteralConstant(value, checkType)
			}
			class.FieldDefaults = append(class.FieldDefaults, int64(len(c.chunk.Constants)))
			class.FieldDefaultFuncs = append(class.FieldDefaultFuncs, -1)
			c.chunk.Constants = append(c.chunk.Constants, value)
		case *ast.FunctionStatement:
			// Flush field metadata into chunk.Classes before compiling
			// methods so staticIntExpr / staticStringExpr can resolve
			// `this.field` against the up-to-date class info.
			c.chunk.Classes[index] = withReservedMembers(class, reserved)
			functionName := stmt.Name.Value + "." + member.Name.Value
			slot := c.functionCursors[strings.ToLower(functionName)]
			compiledMember := *member
			compiledMember.Static = false
			var receiverName string
			var prologue func() error
			if member.Static {
				receiverName = ""
			} else {
				receiverName = "this"
			}
			crossModuleParent := class.ParentIndex < 0 && strings.Contains(class.ParentName, ".")
			if !member.Static && member.Name.Value == stmt.Name.Value && (class.ParentIndex >= 0 || crossModuleParent) && !member.Body.CallsParent() {
				prologue = func() error {
					if class.ParentIndex >= 0 {
						parent := c.chunk.Classes[class.ParentIndex]
						if len(parent.ConstructorIndices) > 0 {
							if _, _, err := c.selectFunctionIndicesCallIgnoringReturn(parent.Name, parent.ConstructorIndices, nil, 1); err != nil {
								return err
							}
						}
					}
					resolved, ok := c.resolveName("this")
					if !ok {
						return fmt.Errorf("auto parent constructor call requires this")
					}
					line, column := member.Body.Token.Line, member.Body.Token.Column
					c.emitAt(OpGetLocal, line, column, resolved.slot)
					c.emitAt(OpCallParentConstructor, line, column, index, 0)
					c.emitAt(OpPop, line, column)
					return nil
				}
			}
			c.defaultOwner = c.injectedDefaults[member]
			err := c.compileFunctionWithPrologue(&compiledMember, functionName, receiverName, prologue)
			c.defaultOwner = nil
			if err != nil {
				return c.withStatementLocation(member, err)
			}
			functionIndex := c.funcs[strings.ToLower(functionName)][slot]
			c.chunk.Functions[functionIndex].ImplicitParentCall = prologue != nil
			if len(c.chunk.Functions[functionIndex].Decorators) > 0 {
				effects = append(effects, classEffect{funcIndex: functionIndex, line: member.Token.Line, column: member.Token.Column})
			}
			if member.Static {
				key := strings.ToLower(member.Name.Value)
				class.StaticMethods[key] = append(class.StaticMethods[key], functionIndex)
				staticDec, err := c.decoratorsMetadata(member.Decorators, "staticMethod", int64(len(class.StaticMethods[key])-1))
				if err != nil {
					return c.withStatementLocation(member, err)
				}
				class.StaticDecorators[key] = append(class.StaticDecorators[key], staticDec...)
			} else if member.Name.Value == stmt.Name.Value {
				class.ConstructorIndices = append(class.ConstructorIndices, functionIndex)
			} else {
				key := strings.ToLower(member.Name.Value)
				class.Methods[key] = append(class.Methods[key], functionIndex)
				methodDec, err := c.decoratorsMetadata(member.Decorators, "method", int64(len(class.Methods[key])-1))
				if err != nil {
					return c.withStatementLocation(member, err)
				}
				class.MethodDecorators[key] = append(class.MethodDecorators[key], methodDec...)
			}
		default:
			return c.withStatementLocation(member, parityErrorf("bytecode compiler does not support class member %T yet", member))
		}
	}
	if stmt.Destructor != nil {
		dtor := stmt.Destructor
		functionName := stmt.Name.Value + ".~" + dtor.Name.Value
		compiled := *dtor
		compiled.Static = false
		if err := c.compileFunctionWithPrologue(&compiled, functionName, "this", nil); err != nil {
			return c.withStatementLocation(dtor, err)
		}
		functionIndex, err := c.lastFunctionIndex(functionName)
		if err != nil {
			return err
		}
		class.DestructorIndex = functionIndex
		c.chunk.Functions[functionIndex].ImplicitParentCall = !dtor.Body.CallsParent()
		if len(c.chunk.Functions[functionIndex].Decorators) > 0 {
			if dtorEffectAt < 0 {
				dtorEffectAt = len(effects)
			}
			effects = append(effects[:dtorEffectAt], append([]classEffect{{funcIndex: functionIndex, line: dtor.Token.Line, column: dtor.Token.Column}}, effects[dtorEffectAt:]...)...)
		}
	}
	class.DeclMarker = c.globalSlot("class "+stmt.Name.Value) + 1
	c.chunk.Classes[index] = class
	delete(c.pendingClasses, index)
	c.emitAt(OpDefineClass, stmt.Token.Line, stmt.Token.Column, index)
	for _, effect := range effects {
		if effect.static == nil {
			if c.chunk.Functions[effect.funcIndex].UpvalueCount == 0 {
				c.chunk.Functions[effect.funcIndex].SourceOrderDecorated = true
				c.emitAt(OpDecorateFunction, effect.line, effect.column, effect.funcIndex)
			}
			continue
		}
		member := effect.static
		if err := c.compileExpressionWithExpected(member.Value, class.StaticTypes[member.Name.Value]); err != nil {
			return c.withStatementLocation(member, err)
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: member.Name.Value})
		c.emitAt(OpSetStaticValue, member.Token.Line, member.Token.Column, index, nameIndex)
		c.emitAt(OpPop, member.Token.Line, member.Token.Column)
	}
	if len(class.Decorators) > 0 {
		c.emitAt(OpDecorateClass, stmt.Token.Line, stmt.Token.Column, index)
	}
	return nil
}

// classEffect is one definition-time side effect of a class body, replayed in declaration order after OpDefineClass.
type classEffect struct {
	funcIndex    int64
	static       *ast.DeclarationStatement
	line, column int
}

// interfaceMembers returns the class members plus the fields and defaults its same-module interfaces provide.
func (c *Compiler) interfaceMembers(stmt *ast.ClassStatement) ([]ast.Statement, error) {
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
	defaults := astDefaultSet{}
	fieldSource := map[string]runtime.InterfaceFieldSource{}
	for _, ifaceRef := range stmt.Implements {
		iface, ok := c.interfaceAST[strings.ToLower(c.nominalTypeRef(ifaceRef).Name)]
		if !ok {
			continue
		}
		for _, inherited := range c.inheritedInterfaceDefaults(iface, nil) {
			if declaredMethods[strings.ToLower(inherited.method.Name.Value)] {
				continue
			}
			if conflict := c.addInheritedDefault(&defaults, inherited); conflict != nil {
				return nil, c.withStatementLocation(stmt, fmt.Errorf("class %s inherits multiple defaults for %s from %s and %s; class must override", stmt.Name.Value, inherited.method.Name.Value, conflict.Name.Value, inherited.owner.Name.Value))
			}
		}
	}
	members := append([]ast.Statement(nil), stmt.Members...)
	visited := map[string]bool{}
	classParams := typeParameterNames(stmt.Generics)
	entered := map[*ast.InterfaceStatement]bool{}
	var collectFields func(ref *ast.TypeRef, ownerParams []string, outer runtime.InterfaceArguments) error
	collectFields = func(ref *ast.TypeRef, ownerParams []string, outer runtime.InterfaceArguments) error {
		ref = c.nominalTypeRef(ref)
		iface, ok := c.interfaceAST[strings.ToLower(ref.Name)]
		if !ok || entered[iface] {
			return nil
		}
		params := typeParameterNames(iface.Generics)
		clause := c.clauseArguments(ref)
		for i, arg := range clause {
			clause[i] = c.expandRecordedTypeAlias(arg)
		}
		args := outer.Bind(params, clause, clause, ownerParams)
		key := iface.Name.Value + "<" + args.Key(params)
		if visited[key] {
			return nil
		}
		visited[key], entered[iface] = true, true
		defer delete(entered, iface)
		for _, field := range iface.Fields {
			key := strings.ToLower(field.Name.Value)
			if declaredFields[key] {
				continue
			}
			typ, bound := runtime.BindTypeRef(field.Type, args.Shown)
			source := runtime.InterfaceFieldSource{Interface: iface.Name.Value, Type: typ.String(), Check: c.qualifyImports(c.expandRecordedTypeAlias(c.resolveTypeRef(typ).String()), classParams, params), Bound: bound}
			if prev, seen := fieldSource[key]; seen {
				if !prev.Agrees(source) {
					return c.withStatementLocation(stmt, fmt.Errorf("class %s inherits field %s from %s (%s) and %s (%s) with conflicting types", stmt.Name.Value, field.Name.Value, prev.Interface, prev.Type, source.Interface, source.Type))
				}
				continue
			}
			fieldSource[key] = source
			if bound {
				typed := *field
				typed.Type = typ
				field = &typed
			}
			members = append(members, field)
		}
		for _, parentRef := range iface.Parents {
			if err := collectFields(parentRef, params, args); err != nil {
				return err
			}
		}
		return nil
	}
	for _, ifaceRef := range stmt.Implements {
		if err := collectFields(ifaceRef, nil, runtime.InterfaceArguments{}); err != nil {
			return nil, err
		}
	}
	for _, key := range defaults.order {
		for _, def := range defaults.methods[key] {
			c.injectedDefaults[def] = defaults.owner[key]
			members = append(members, def)
		}
	}
	return members, nil
}

// astDefaultSet holds, per lowercased method name, the overloads one interface supplies.
type astDefaultSet struct {
	order   []string
	owner   map[string]*ast.InterfaceStatement
	methods map[string][]*ast.FunctionStatement
}

// addInheritedDefault records inherited, keeping the most derived interface's overloads per name; it returns the owner of a conflicting unrelated set.
func (c *Compiler) addInheritedDefault(set *astDefaultSet, inherited astInterfaceDefault) *ast.InterfaceStatement {
	if set.owner == nil {
		set.owner = map[string]*ast.InterfaceStatement{}
		set.methods = map[string][]*ast.FunctionStatement{}
	}
	key := strings.ToLower(inherited.method.Name.Value)
	prev, seen := set.owner[key]
	if !seen {
		set.order = append(set.order, key)
	} else if prev != inherited.owner {
		if c.interfaceASTExtends(prev, inherited.owner, nil) {
			return nil
		}
		if !c.interfaceASTExtends(inherited.owner, prev, nil) {
			return prev
		}
		set.methods[key] = nil
	}
	set.owner[key] = inherited.owner
	if !slices.Contains(set.methods[key], inherited.method) {
		set.methods[key] = append(set.methods[key], inherited.method)
	}
	return nil
}

type astInterfaceDefault struct {
	method *ast.FunctionStatement
	owner  *ast.InterfaceStatement
}

func (c *Compiler) inheritedInterfaceDefaults(iface *ast.InterfaceStatement, visiting map[*ast.InterfaceStatement]bool) []astInterfaceDefault {
	if visiting[iface] {
		return nil
	}
	if visiting == nil {
		visiting = map[*ast.InterfaceStatement]bool{}
	}
	visiting[iface] = true
	defer delete(visiting, iface)
	own := map[string]bool{}
	var out []astInterfaceDefault
	for _, def := range iface.Defaults {
		own[strings.ToLower(def.Name.Value)] = true
		out = append(out, astInterfaceDefault{def, iface})
	}
	for _, parentRef := range iface.Parents {
		parent, ok := c.interfaceAST[strings.ToLower(c.nominalTypeRef(parentRef).Name)]
		if !ok {
			continue
		}
		for _, inherited := range c.inheritedInterfaceDefaults(parent, visiting) {
			if !own[strings.ToLower(inherited.method.Name.Value)] {
				out = append(out, inherited)
			}
		}
	}
	return out
}

func (c *Compiler) interfaceASTExtends(iface, ancestor *ast.InterfaceStatement, visiting map[*ast.InterfaceStatement]bool) bool {
	if visiting[iface] {
		return false
	}
	if visiting == nil {
		visiting = map[*ast.InterfaceStatement]bool{}
	}
	visiting[iface] = true
	for _, parentRef := range iface.Parents {
		parent, ok := c.interfaceAST[strings.ToLower(c.nominalTypeRef(parentRef).Name)]
		if ok && (parent == ancestor || c.interfaceASTExtends(parent, ancestor, visiting)) {
			return true
		}
	}
	return false
}

// clauseArguments are the type arguments of an extends or implements clause, with this file's aliases expanded.
func (c *Compiler) clauseArguments(ref *ast.TypeRef) []string {
	var args []string
	for _, arg := range ref.Arguments {
		args = append(args, c.resolveTypeRef(arg).String())
	}
	return args
}

// qualifyImports spells each imported name in typ with its module, leaving out the type parameters in scope.
func (c *Compiler) qualifyImports(typ string, typeParams ...[]string) string {
	return native.QualifyTypeNames(typ, func(name string) string {
		for _, params := range typeParams {
			if slices.Contains(params, name) {
				return name
			}
		}
		if imported, ok := c.fromImports[name]; ok {
			return imported
		}
		return c.resolveQualifiedClassName(name)
	})
}

func (c *Compiler) compileInterfaceStatement(stmt *ast.InterfaceStatement) error {
	c.interfaceAST[strings.ToLower(stmt.Name.Value)] = stmt
	index := c.declareInterface(stmt.Name.Value)
	iface := c.chunk.Interfaces[index]
	iface.Doc = stmt.Doc
	iface.DefLine, iface.DefColumn = int64(stmt.Token.Line), int64(stmt.Token.Column)
	iface.TypeParameters = typeParameterNames(stmt.Generics)
	iface.Parents = iface.Parents[:0]
	iface.ParentArguments = nil
	iface.Methods = iface.Methods[:0]
	iface.Fields = iface.Fields[:0]
	iface.FieldTypes = iface.FieldTypes[:0]
	iface.FieldCheckTypes = iface.FieldCheckTypes[:0]
	iface.Defaults = nil
	for _, written := range stmt.Parents {
		parent := c.nominalTypeRef(written)
		iface.ParentArguments = append(iface.ParentArguments, c.clauseArguments(parent))
		if _, ok := c.interfaces[strings.ToLower(parent.Name)]; !ok {
			qualified, imported := c.fromImports[parent.Name]
			if !imported {
				if !strings.Contains(parent.Name, ".") {
					return fmt.Errorf("bytecode compiler parent interface %s is not declared", written.Name)
				}
				// The VM resolves a foreign parent through the loader by module path, so store `module.path.Base`.
				qualified = c.resolveQualifiedClassName(parent.Name)
			}
			iface.Parents = append(iface.Parents, qualified)
			c.emitConstant(runtime.String{Value: written.Name}, written.Token.Line, written.Token.Column)
			c.emitAt(OpCheckInterfaceParent, written.Token.Line, written.Token.Column, int64(index), int64(len(iface.Parents)-1))
			continue
		}
		iface.Parents = append(iface.Parents, parent.Name)
	}
	for _, method := range stmt.Methods {
		iface.Methods = append(iface.Methods, reflectFunctionMetadataFromSignature(c, method))
	}
	for _, field := range stmt.Fields {
		iface.Fields = append(iface.Fields, field.Name.Value)
		typeStr, checkType := "", ""
		if field.Type != nil {
			typeStr = field.Type.WrittenString()
			checkType = c.expandRecordedTypeAlias(c.resolveTypeRef(field.Type).String())
		}
		iface.FieldTypes = append(iface.FieldTypes, typeStr)
		iface.FieldCheckTypes = append(iface.FieldCheckTypes, checkType)
	}
	if len(stmt.Defaults) > 0 {
		iface.Defaults = make(map[string][]int64, len(stmt.Defaults))
		for _, def := range stmt.Defaults {
			fnIndex, err := c.compileInterfaceDefault(stmt, def)
			if err != nil {
				return err
			}
			key := strings.ToLower(def.Name.Value)
			iface.Defaults[key] = append(iface.Defaults[key], fnIndex)
		}
	}
	iface.DeclMarker = c.globalSlot("interface "+stmt.Name.Value) + 1
	c.chunk.Interfaces[index] = iface
	c.emitAt(OpDeclareInterface, stmt.Token.Line, stmt.Token.Column, index)
	return nil
}

func (c *Compiler) compileInterfaceDefault(iface *ast.InterfaceStatement, def *ast.FunctionStatement) (int64, error) {
	wrapped := *def
	wrapped.Static = false
	functionName := iface.Name.Value + "." + def.Name.Value
	c.defaultOwner = iface
	err := c.compileFunction(&wrapped, functionName, "this")
	c.defaultOwner = nil
	if err != nil {
		return -1, err
	}
	return c.lastFunctionIndex(functionName)
}

func (c *Compiler) classHasSubclassOverriding(classIndex int64, methodName string) bool {
	lowered := strings.ToLower(methodName)
	for i := range c.chunk.Classes {
		if int64(i) == classIndex {
			continue
		}
		sub := c.chunk.Classes[i]
		for ancestor := sub.ParentIndex; ancestor >= 0 && int(ancestor) < len(c.chunk.Classes); {
			if ancestor == classIndex {
				if _, hasMethod := sub.Methods[lowered]; hasMethod {
					return true
				}
				// An exported descendant can be subclassed and the method overridden by another module.
				if c.exportedClasses[strings.ToLower(sub.Name)] {
					return true
				}
				break
			}
			ancestor = c.chunk.Classes[ancestor].ParentIndex
		}
	}
	return false
}

func (c *Compiler) declareClass(name string) int64 {
	key := strings.ToLower(name)
	if index, ok := c.classes[key]; ok {
		return index
	}
	index := int64(len(c.chunk.Classes))
	c.classes[key] = index
	c.chunk.Classes = append(c.chunk.Classes, ClassInfo{
		Name:            name,
		ParentIndex:     -1,
		DestructorIndex: -1,
		Methods:         map[string][]int64{},
		StaticValues:    map[string]int64{},
		StaticMethods:   map[string][]int64{},
	})
	return index
}

func (c *Compiler) declareInterface(name string) int64 {
	key := strings.ToLower(name)
	if index, ok := c.interfaces[key]; ok {
		return index
	}
	index := int64(len(c.chunk.Interfaces))
	c.interfaces[key] = index
	c.chunk.Interfaces = append(c.chunk.Interfaces, InterfaceInfo{Name: name})
	return index
}

func (c *Compiler) compileEnumStatement(original *ast.EnumStatement) error {
	// Injected interface defaults must not leak into the AST the evaluator runs.
	local := *original
	local.Methods = append([]*ast.FunctionStatement(nil), original.Methods...)
	stmt := &local
	index := c.declareEnum(stmt)
	enumDef, _ := c.chunk.Constants[index].(*runtime.EnumDef)
	if err := c.injectEnumInterfaceMethods(stmt); err != nil {
		return err
	}
	var decorated []int64
	if len(stmt.Methods) > 0 && enumDef != nil {
		enumDef.MethodIndices = map[string][]int64{}
		for _, member := range stmt.Methods {
			if err := c.checkEnumMethodCollision(stmt, member.Name.Value); err != nil {
				return err
			}
			functionName := stmt.Name.Value + "." + member.Name.Value
			compiledMember := *member
			compiledMember.Static = false
			c.defaultOwner = c.injectedDefaults[member]
			err := c.compileFunctionWithPrologue(&compiledMember, functionName, "this", nil)
			c.defaultOwner = nil
			if err != nil {
				return c.withStatementLocation(member, err)
			}
			functionIndex, err := c.lastFunctionIndex(functionName)
			if err != nil {
				return err
			}
			key := strings.ToLower(member.Name.Value)
			enumDef.MethodIndices[key] = append(enumDef.MethodIndices[key], functionIndex)
			if len(c.chunk.Functions[functionIndex].Decorators) > 0 && c.chunk.Functions[functionIndex].UpvalueCount == 0 {
				decorated = append(decorated, functionIndex)
			}
		}
	}
	if enumDef != nil {
		for _, ifaceRef := range stmt.Implements {
			nominal := c.nominalTypeRef(ifaceRef)
			name := nominal.Name
			enumDef.ImplementsArguments = append(enumDef.ImplementsArguments, c.clauseArguments(nominal))
			if _, local := c.interfaces[strings.ToLower(name)]; !local {
				if strings.Contains(name, ".") {
					name = c.resolveQualifiedClassName(name)
				} else if qual, ok := c.fromImports[name]; ok {
					name = qual
				}
			}
			enumDef.Implements = append(enumDef.Implements, name)
		}
		if err := c.checkEnumConformance(stmt, enumDef); err != nil {
			return err
		}
	}
	for _, functionIndex := range decorated {
		c.chunk.Functions[functionIndex].SourceOrderDecorated = true
		info := c.chunk.Functions[functionIndex]
		c.emitAt(OpDecorateFunction, int(info.DefLine), int(info.DefColumn), functionIndex)
	}
	c.emitAt(OpConstant, stmt.Token.Line, stmt.Token.Column, index)
	slot := c.globalSlot(stmt.Name.Value)
	c.emitAt(OpDefineGlobal, stmt.Token.Line, stmt.Token.Column, slot)
	return nil
}

// injectEnumInterfaceMethods appends an interface's default method bodies to
// the enum's method list for any method the enum leaves unimplemented.
func (c *Compiler) injectEnumInterfaceMethods(stmt *ast.EnumStatement) error {
	declared := map[string]bool{}
	for _, m := range stmt.Methods {
		declared[strings.ToLower(m.Name.Value)] = true
	}
	defaults := astDefaultSet{}
	for _, ifaceRef := range stmt.Implements {
		iface, ok := c.interfaceAST[strings.ToLower(c.nominalTypeRef(ifaceRef).Name)]
		if !ok {
			continue
		}
		for _, inherited := range c.inheritedInterfaceDefaults(iface, nil) {
			if declared[strings.ToLower(inherited.method.Name.Value)] {
				continue
			}
			if conflict := c.addInheritedDefault(&defaults, inherited); conflict != nil {
				return c.withStatementLocation(stmt, fmt.Errorf("enum %s inherits multiple defaults for %s from %s and %s; enum must override", stmt.Name.Value, inherited.method.Name.Value, conflict.Name.Value, inherited.owner.Name.Value))
			}
		}
	}
	for _, key := range defaults.order {
		for _, def := range defaults.methods[key] {
			c.injectedDefaults[def] = defaults.owner[key]
			stmt.Methods = append(stmt.Methods, def)
		}
	}
	return nil
}

func (c *Compiler) checkEnumMethodCollision(stmt *ast.EnumStatement, name string) error {
	switch strings.ToLower(name) {
	case "variant", "fields":
		return c.withStatementLocation(stmt, fmt.Errorf("enum %s method %q collides with a built-in variant accessor", stmt.Name.Value, name))
	case "value":
		if stmt.BackingType != nil {
			return c.withStatementLocation(stmt, fmt.Errorf("enum %s method %q collides with a built-in variant accessor", stmt.Name.Value, name))
		}
	}
	return nil
}

func (c *Compiler) checkEnumConformance(stmt *ast.EnumStatement, enumDef *runtime.EnumDef) error {
	for _, ifaceRef := range stmt.Implements {
		iface, ok := c.interfaceAST[strings.ToLower(c.nominalTypeRef(ifaceRef).Name)]
		if !ok {
			continue
		}
		if err := c.checkEnumImplementsInterface(stmt, enumDef, iface); err != nil {
			return err
		}
	}
	return nil
}

func (c *Compiler) checkEnumImplementsInterface(stmt *ast.EnumStatement, enumDef *runtime.EnumDef, iface *ast.InterfaceStatement) error {
	for _, parentRef := range iface.Parents {
		if parent, ok := c.interfaceAST[strings.ToLower(c.nominalTypeRef(parentRef).Name)]; ok {
			if err := c.checkEnumImplementsInterface(stmt, enumDef, parent); err != nil {
				return err
			}
		}
	}
	for _, sig := range iface.Methods {
		if len(enumDef.MethodIndices[strings.ToLower(sig.Name.Value)]) == 0 {
			return c.withStatementLocation(stmt, fmt.Errorf("enum %s implements %s but is missing compatible method %s", stmt.Name.Value, iface.Name.Value, sig.Name.Value))
		}
	}
	return nil
}

func (c *Compiler) declareEnum(stmt *ast.EnumStatement) int64 {
	key := strings.ToLower(stmt.Name.Value)
	if index, ok := c.enums[key]; ok {
		return index
	}
	enumDef := &runtime.EnumDef{Name: stmt.Name.Value, Doc: stmt.Doc, DefLine: int64(stmt.Token.Line), DefColumn: int64(stmt.Token.Column)}
	if stmt.BackingType != nil {
		enumDef.BackingType = stmt.BackingType.Name
	}
	for _, v := range stmt.Variants {
		backingValue, err := enumBackingValue(v.BackingValue)
		if err != nil {
			backingValue = nil
		}
		enumDef.Variants = append(enumDef.Variants, runtime.EnumVariantDefRuntime{
			Name:         v.Name.Value,
			FieldCount:   len(v.FieldTypes),
			BackingValue: backingValue,
			FieldTypes:   runtime.EnumPayloadTypes(v.FieldTypes),
		})
	}
	index := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, enumDef)
	c.enums[key] = index
	return index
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

func (c *Compiler) declareTypeAlias(stmt *ast.TypeAliasStatement) {
	if stmt == nil || stmt.Name == nil || stmt.Type == nil || stmt.ExportOnly {
		return
	}
	c.typeAliases[strings.ToLower(stmt.Name.Value)] = c.resolveTypeRef(stmt.Type)
}

// resolveReflectClassAliases runs after every alias is declared so a forward alias in extends/implements reflects its target.
func (c *Compiler) resolveReflectClassAliases(program *ast.Program) {
	nominal := func(ref *ast.TypeRef) string {
		name := c.nominalTypeRef(ref).Name
		if qual, ok := c.fromImports[name]; ok {
			return qual
		}
		return name
	}
	for _, stmt := range program.Statements {
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
		}
		class, ok := stmt.(*ast.ClassStatement)
		if !ok || class.Name == nil {
			continue
		}
		target, ok := c.reflectClasses[strings.ToLower(class.Name.Value)]
		if !ok || target.Class == nil {
			continue
		}
		if class.Extends != nil {
			target.Class.Parent = nominal(class.Extends)
		}
		for i, iface := range class.Implements {
			if i < len(target.Class.Interfaces) {
				target.Class.Interfaces[i] = nominal(iface)
			}
		}
	}
}

// nominalTypeRef follows same-module aliases in an extends or implements clause to the type they name.
func (c *Compiler) nominalTypeRef(ref *ast.TypeRef) *ast.TypeRef {
	out := ref
	for depth := 0; depth < 16; depth++ {
		if out == nil || out.Operator != "" || strings.Contains(out.Name, ".") {
			return out
		}
		key := strings.ToLower(out.Name)
		if _, ok := c.classes[key]; ok {
			return out
		}
		if _, ok := c.interfaces[key]; ok {
			return out
		}
		alias, ok := c.typeAliases[key]
		if !ok || alias.Operator != "" || alias.Nullable || alias.ListAlias {
			return out
		}
		next := cloneTypeRef(alias)
		if len(next.Arguments) == 0 {
			next.Arguments = out.Arguments
		}
		out = next
	}
	return out
}

// appendFieldDecorators grows the parallel FieldDecorators slice up
// to the given field index (filling intermediate slots with nil) and
// stores the metadata derived from the AST decorators. Keeps the
// slice length aligned with FieldNames so the encoder writes a
// matching number of entries. Argument-decoding errors are silently
// ignored to keep field declarations parseable even when the user
// hasn't yet introduced the constants their decorator args
// reference; the runtime simply sees an empty decorator list for
// that field.
// hasImmutableFieldDecorator reports whether a field is annotated `@immutable`
// (no arguments) - the set-once field marker.
func hasImmutableFieldDecorator(decorators []ast.Decorator) bool {
	for _, dec := range decorators {
		if dec.Name != nil && dec.Name.Value == "immutable" && len(dec.Arguments) == 0 {
			return true
		}
	}
	return false
}

// withoutImmutableDecorator returns decorators with the bare `@immutable`
// removed, so it is not also stored as a reflectable/callable field decorator.
func withoutImmutableDecorator(decorators []ast.Decorator) []ast.Decorator {
	out := make([]ast.Decorator, 0, len(decorators))
	for _, dec := range decorators {
		if dec.Name != nil && dec.Name.Value == "immutable" && len(dec.Arguments) == 0 {
			continue
		}
		out = append(out, dec)
	}
	return out
}

func (c *Compiler) appendFieldDecorators(existing [][]runtime.DecoratorMetadata, fieldIndex int, decorators []ast.Decorator) [][]runtime.DecoratorMetadata {
	for len(existing) <= fieldIndex {
		existing = append(existing, nil)
	}
	if len(decorators) == 0 {
		return existing
	}
	metas, err := c.decoratorsMetadata(decorators, "field", 0)
	if err != nil {
		return existing
	}
	existing[fieldIndex] = metas
	return existing
}

func (c *Compiler) decoratorsMetadata(decorators []ast.Decorator, target string, overload int64) ([]runtime.DecoratorMetadata, error) {
	metadata := make([]runtime.DecoratorMetadata, 0, len(decorators))
	for position, decorator := range decorators {
		item := runtime.DecoratorMetadata{
			Target:    target,
			Position:  int64(position),
			Overload:  overload,
			Line:      int64(decorator.Token.Line),
			Column:    int64(decorator.Token.Column),
			NamedArgs: map[string]runtime.Value{},
		}
		if decorator.Name != nil {
			item.Name = decorator.Name.Value
		}
		for _, arg := range decorator.Arguments {
			value, err := c.decoratorConstantValue(arg.Value)
			if err != nil {
				return nil, fmt.Errorf("decorator @%s: %w", item.Name, err)
			}
			if arg.Name != nil {
				item.NamedArgs[arg.Name.Value] = value
			} else {
				item.Args = append(item.Args, value)
			}
		}
		metadata = append(metadata, item)
	}
	return metadata, nil
}

func (c *Compiler) decoratorConstantValue(expr ast.Expression) (runtime.Value, error) {
	if value, err := c.constantValueFromExpression(expr); err == nil {
		return value, nil
	}
	switch expr := expr.(type) {
	case *ast.ListLiteral:
		values := make([]runtime.Value, 0, len(expr.Elements))
		for _, element := range expr.Elements {
			value, err := c.decoratorConstantValue(element)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return &runtime.List{Elements: values}, nil
	case *ast.DictLiteral:
		entries := map[string]runtime.DictEntry{}
		for _, entry := range expr.Entries {
			key, err := c.decoratorConstantValue(entry.Key)
			if err != nil {
				return nil, err
			}
			value, err := c.decoratorConstantValue(entry.Value)
			if err != nil {
				return nil, err
			}
			entries[native.DictKey(key)] = runtime.DictEntry{Key: key, Value: value}
		}
		return runtime.DictFromEntries(entries, nil), nil
	case *ast.SetLiteral:
		entries := map[string]runtime.SetEntry{}
		for _, element := range expr.Elements {
			value, err := c.decoratorConstantValue(element)
			if err != nil {
				return nil, err
			}
			entries[native.DictKey(value)] = runtime.SetEntry{Value: value}
		}
		return runtime.NewSet(entries), nil
	default:
		if kind := ast.DecoratorReferenceKind(expr); kind != "" {
			return c.decoratorThunk(expr, kind == "type")
		}
		return nil, fmt.Errorf("unsupported decorator argument expression %s", expr.String())
	}
}

// decoratorThunk reserves a module-scope function returning a type or function decorator argument; its body is compiled once every module-level name is declared.
func (c *Compiler) decoratorThunk(expr ast.Expression, isType bool) (runtime.Value, error) {
	if thunk, ok := c.decoratorThunks[expr]; ok {
		return thunk, nil
	}
	thunk := runtime.DecoratorThunk{Function: c.declareFunction(inlineFrameName), Type: isType, Source: expr.String()}
	c.decoratorThunks[expr] = thunk
	c.pendingThunks = append(c.pendingThunks, expr)
	return thunk, nil
}

func (c *Compiler) compileDecoratorThunks() error {
	for _, expr := range c.pendingThunks {
		tok := decoratorArgToken(expr)
		index := c.decoratorThunks[expr].Function
		literal := &ast.FunctionLiteral{
			Token: tok,
			Body:  &ast.BlockStatement{Token: tok, Statements: []ast.Statement{&ast.ReturnStatement{Token: tok, Value: expr}}},
		}
		if err := c.compileFunctionLiteralAt(literal, index); err != nil {
			return fmt.Errorf("line %d:%d: decorator argument %s: %w", tok.Line, tok.Column, c.program.WrittenNames(expr.String()), err)
		}
		if c.chunk.Functions[index].UpvalueCount > 0 {
			return fmt.Errorf("line %d:%d: decorator argument %s may only reference module-level names", tok.Line, tok.Column, c.program.WrittenNames(expr.String()))
		}
		c.emitAt(OpPop, tok.Line, tok.Column)
	}
	c.pendingThunks = nil
	return nil
}

func decoratorArgToken(expr ast.Expression) token.Token {
	switch e := expr.(type) {
	case *ast.Identifier:
		return e.Token
	case *ast.SelectorExpression:
		return e.Token
	case *ast.FunctionLiteral:
		return e.Token
	}
	return token.Token{}
}

// foreignRootedChain reports whether classInfo's same-chunk chain ends at a parent from another module.
func (c *Compiler) foreignRootedChain(classInfo ClassInfo) bool {
	for depth := 0; depth < 256; depth++ {
		if classInfo.ParentIndex < 0 || int(classInfo.ParentIndex) >= len(c.chunk.Classes) {
			return strings.Contains(classInfo.ParentName, ".") && !isBuiltinErrorClass(classInfo.ParentName)
		}
		classInfo = c.chunk.Classes[classInfo.ParentIndex]
	}
	return false
}

func (c *Compiler) classExtendsBuiltinError(classInfo ClassInfo) bool {
	for {
		if classInfo.ParentIndex < 0 || int(classInfo.ParentIndex) >= len(c.chunk.Classes) {
			return isBuiltinErrorClass(classInfo.ParentName)
		}
		classInfo = c.chunk.Classes[classInfo.ParentIndex]
	}
}

// typedIntLiteralConstant converts an integer literal constant to a float or decimal target type.
func typedIntLiteralConstant(value runtime.Value, target string) runtime.Value {
	switch strings.TrimPrefix(target, "?") {
	case "float", "decimal":
		if converted, err := castValue(value, strings.TrimPrefix(target, "?")); err == nil {
			return converted
		}
	}
	return value
}

// staticFieldType is the declared type of a static field, searching the same-chunk parent chain.
func (c *Compiler) staticFieldType(classIndex int64, name string) string {
	for ci := classIndex; ci >= 0 && int(ci) < len(c.chunk.Classes); ci = c.chunk.Classes[ci].ParentIndex {
		if typ, ok := c.chunk.Classes[ci].StaticTypes[name]; ok {
			return typ
		}
		if _, ok := c.chunk.Classes[ci].StaticValues[name]; ok {
			return ""
		}
	}
	return ""
}
