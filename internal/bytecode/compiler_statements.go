package bytecode

import (
	"fmt"
	"geblang/internal/ast"
	argbinding "geblang/internal/binding"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"geblang/internal/token"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func (c *Compiler) compileStatement(stmt ast.Statement) error {
	switch stmt := stmt.(type) {
	case *ast.ModuleStatement:
		return nil
	case *ast.ImportStatement:
		if isEvaluatorOnlyBuiltinImport(stmt.Path) {
			return c.withStatementLocation(stmt, parityErrorf("bytecode compiler does not support builtin module %s yet", strings.Join(stmt.Path, ".")))
		}
		c.declareNativeInterfacesForImport(stmt.Path)
		if !isBytecodeImportModule(stmt.Path) {
			alias := stmt.ModuleName()
			if alias == "" {
				return fmt.Errorf("empty import path")
			}
			canonical := strings.Join(stmt.Path, ".")
			// Record the alias so resolveQualifiedClassName can rewrite
			// `alias.Class` references (e.g. `extends mymod.Foo`) into
			// their canonical `module.Class` form for cross-module
			// parent-class dispatch.
			c.setModuleAlias(alias, canonical, true)
			canonicalIndex := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: canonical})
			aliasIndex := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: alias})
			c.emitAt(OpImportModule, stmt.Token.Line, stmt.Token.Column, canonicalIndex, aliasIndex, c.importSlot(alias, stmt.Token.Line, stmt.Token.Column))
			return nil
		}
		// Native (bytecode-callable) imports: register the alias-to-canonical
		// mapping so later `alias.fn(...)` calls can be dispatched as
		// `canonical.fn(...)` by the same module-recognition path that
		// handles unaliased calls. The unaliased form maps a name to
		// itself, which is a harmless no-op in canonicalModule().
		c.setModuleAlias(stmt.ModuleName(), strings.Join(stmt.Path, "."), false)
		return nil
	case *ast.FromImportStatement:
		if isEvaluatorOnlyBuiltinImport(stmt.Path) {
			return c.withStatementLocation(stmt, parityErrorf("bytecode compiler does not support builtin module %s yet", strings.Join(stmt.Path, ".")))
		}
		canonical := strings.Join(stmt.Path, ".")
		isNative := isBytecodeImportModule(stmt.Path)
		canonicalIdx := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: canonical})
		nativeFlag := int64(0)
		if isNative {
			nativeFlag = 1
		}
		operands := []int64{canonicalIdx, nativeFlag, int64(len(stmt.Names))}
		for _, item := range stmt.Names {
			if item.Name == nil {
				return c.withStatementLocation(stmt, fmt.Errorf("from %s import: empty name", canonical))
			}
			nameIdx := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: item.Name.Value})
			slot := c.importSlot(item.Local(), item.Name.Token.Line, item.Name.Token.Column)
			if !c.inGlobalScope() {
				c.scopedFromImports[slot] = canonical + "." + item.Name.Value
			}
			operands = append(operands, nameIdx, slot)
			if !c.inGlobalScope() && !c.claimScopedImportType(item.Local(), canonical+"."+item.Name.Value) {
				continue
			}
			if !isNative || native.IsNativeType(canonical, item.Name.Value) {
				c.recordTypeImport(item.Local(), canonical+"."+item.Name.Value)
			}
		}
		c.emitAt(OpImportFrom, stmt.Token.Line, stmt.Token.Column, operands...)
		return nil
	case *ast.ExportStatement:
		if err := c.compileStatement(stmt.Statement); err != nil {
			return err
		}
		if decl, ok := stmt.Statement.(*ast.DeclarationStatement); ok && decl.Name != nil {
			c.chunk.Exports = append(c.chunk.Exports, ExportInfo{Name: decl.Name.Value, Slot: c.globalSlot(decl.Name.Value), FunctionIndex: -1, ClassIndex: -1, InterfaceIndex: -1, Variable: decl.Kind != "const"})
		}
		if ds, ok := stmt.Statement.(*ast.DestructuringStatement); ok && ds.Define {
			for _, name := range ds.Names {
				c.chunk.Exports = append(c.chunk.Exports, ExportInfo{Name: name.Value, Slot: c.globalSlot(name.Value), FunctionIndex: -1, ClassIndex: -1, InterfaceIndex: -1, Variable: !ds.Const})
			}
		}
		if fn, ok := stmt.Statement.(*ast.FunctionStatement); ok && fn.Name != nil {
			indices := c.funcs[strings.ToLower(fn.Name.Value)]
			if len(indices) == 0 {
				return c.withStatementLocation(stmt, fmt.Errorf("unknown bytecode function %s", fn.Name.Value))
			}
			if len(indices) == 1 {
				c.chunk.Exports = append(c.chunk.Exports, ExportInfo{Name: fn.Name.Value, Slot: -1, FunctionIndex: indices[0], ClassIndex: -1, InterfaceIndex: -1})
			} else {
				c.chunk.Exports = append(c.chunk.Exports, ExportInfo{Name: fn.Name.Value, Slot: -1, FunctionIndex: -1, ClassIndex: -1, InterfaceIndex: -1, OverloadIndices: append([]int64(nil), indices...)})
			}
		}
		if class, ok := stmt.Statement.(*ast.ClassStatement); ok && class.Name != nil {
			c.chunk.Exports = append(c.chunk.Exports, ExportInfo{Name: class.Name.Value, Slot: -1, FunctionIndex: -1, ClassIndex: c.classes[strings.ToLower(class.Name.Value)], InterfaceIndex: -1})
		}
		if iface, ok := stmt.Statement.(*ast.InterfaceStatement); ok && iface.Name != nil {
			c.chunk.Exports = append(c.chunk.Exports, ExportInfo{Name: iface.Name.Value, Slot: -1, FunctionIndex: -1, ClassIndex: -1, InterfaceIndex: c.interfaces[strings.ToLower(iface.Name.Value)]})
		}
		if enum, ok := stmt.Statement.(*ast.EnumStatement); ok && enum.Name != nil {
			c.chunk.Exports = append(c.chunk.Exports, ExportInfo{Name: enum.Name.Value, Slot: c.globalSlot(enum.Name.Value), FunctionIndex: -1, ClassIndex: -1, InterfaceIndex: -1})
		}
		return nil
	case *ast.InitStatement:
		return c.compileBlock(stmt.Body)
	case *ast.TypeAliasStatement:
		c.declareTypeAlias(stmt)
		return nil
	case *ast.DeclarationStatement:
		if err := c.checkLocalDeclaration(stmt.Name.Value, false); err != nil {
			return err
		}
		declType := c.bytecodeTypeName(stmt.Type)
		// An explicit `any` stays opaque; only an untyped declaration takes its initializer's type.
		if declType == "any" && stmt.Type == nil && stmt.Value != nil {
			declType = c.expressionStaticType(stmt.Value)
		}
		declRef := c.resolvedDeclarationType(stmt.Type)
		var checkedValue ast.Expression
		selfSlot := int64(-1)
		if stmt.Value == nil {
			c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
		} else {
			expected := declType
			if expected == "any" {
				expected = ""
			}
			value := stmt.Value
			if injected, ok := annotationConstructorCall(stmt); ok {
				value = injected
			}
			if !c.inGlobalScope() && closureReferences(value, stmt.Name.Value) {
				selfSlot = c.reserveLocal(stmt.Name.Value, stmt.Token.Line, stmt.Token.Column)
				c.pendingLocals = append(c.pendingLocals, pendingLocal{name: stmt.Name.Value, slot: selfSlot, declared: declRef, scopeDepth: len(c.scopes), funcDepth: len(c.localsStack)})
			}
			err := c.compileExpressionWithExpected(value, expected)
			if selfSlot >= 0 {
				c.pendingLocals = c.pendingLocals[:len(c.pendingLocals)-1]
			}
			if err != nil {
				return err
			}
			c.emitTypedVariableCheck(declRef, value, stmt.Token.Line, stmt.Token.Column)
			checkedValue = value
		}
		// When the declared type has explicit type arguments (e.g. Box<int>), emit
		// OpSetTypeBindings so the constructed instance carries the declared bindings
		// rather than ones inferred from the constructor argument types.
		if stmt.Type != nil && stmt.Type.Operator == "" && len(stmt.Type.Arguments) > 0 {
			if classIdx, ok := c.classes[strings.ToLower(stmt.Type.Name)]; ok && int(classIdx) < len(c.chunk.Classes) {
				classInfo := c.chunk.Classes[classIdx]
				if len(classInfo.TypeParameters) > 0 {
					operands := []int64{0}
					count := int64(0)
					for i, arg := range stmt.Type.Arguments {
						if i >= len(classInfo.TypeParameters) {
							break
						}
						if arg == nil {
							continue
						}
						paramNameIdx := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: classInfo.TypeParameters[i]})
						typeNameIdx := int64(len(c.chunk.Constants))
						c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: c.bytecodeTypeNameForParam(arg, nil)})
						operands = append(operands, paramNameIdx, typeNameIdx)
						count++
					}
					if count > 0 {
						operands[0] = count
						c.emitAt(OpSetTypeBindings, stmt.Token.Line, stmt.Token.Column, operands...)
					}
				}
			}
		}
		if stmt.Kind == "const" {
			c.emitAt(OpShallowFreeze, stmt.Token.Line, stmt.Token.Column)
		}
		checked := stmt.Type != nil && c.checkedDeclaration(declType, declRef, checkedValue)
		inferred := stmt.Type == nil && stmt.Kind != "const" && declType != "" && declType != "any"
		if c.inGlobalScope() {
			slot := c.globalSlot(stmt.Name.Value)
			c.globalTypes[stmt.Name.Value] = declType
			c.globalDeclared[stmt.Name.Value] = declRef
			c.globalChecked[stmt.Name.Value] = checked
			c.globalExact[stmt.Name.Value] = c.letExactClass(stmt)
			c.markGlobalInitialized(stmt.Name.Value)
			if inferred && !c.letTypeStable(stmt, declType) {
				c.globalTypes[stmt.Name.Value] = ""
			}
			c.emitAt(OpDefineGlobal, stmt.Token.Line, stmt.Token.Column, slot)
			return nil
		}
		if selfSlot >= 0 {
			c.scopes[len(c.scopes)-1][stmt.Name.Value] = binding{kind: "local", slot: selfSlot, typ: declType, declared: declRef}
			c.emitAt(OpSetLocal, stmt.Token.Line, stmt.Token.Column, selfSlot)
			c.markDiscarded()
		} else {
			c.emitLocalDeclaration(stmt.Name.Value, declType, declRef, stmt.Token.Line, stmt.Token.Column)
		}
		if checked {
			c.markLocalChecked(stmt.Name.Value)
		}
		if exact := c.letExactClass(stmt); exact != "" {
			c.markLocalExact(stmt.Name.Value, exact)
		}
		if inferred && !c.letTypeStable(stmt, declType) {
			c.clearLocalType(stmt.Name.Value)
		}
		return nil
	case *ast.DestructuringStatement:
		return c.compileDestructuringStatement(stmt)
	case *ast.IfStatement:
		return c.compileIfStatement(stmt)
	case *ast.WhileStatement:
		return c.compileWhileStatement(stmt)
	case *ast.ForStatement:
		return c.compileForStatement(stmt)
	case *ast.MatchStatement:
		return c.compileMatchStatement(stmt)
	case *ast.SelectStatement:
		return c.compileSelectStatement(stmt)
	case *ast.FunctionStatement:
		return c.compileFunctionStatement(stmt)
	case *ast.ClassStatement:
		return c.compileClassStatement(stmt)
	case *ast.InterfaceStatement:
		return c.compileInterfaceStatement(stmt)
	case *ast.EnumStatement:
		return c.compileEnumStatement(stmt)
	case *ast.TryStatement:
		return c.compileTryStatement(stmt)
	case *ast.WithStatement:
		return c.compileWithStatement(stmt)
	case *ast.DelStatement:
		return c.compileDelStatement(stmt)
	case *ast.SimpleStatement:
		return c.compileSimpleStatement(stmt)
	case *ast.ReturnStatement:
		returnSlot := int64(-1)
		if c.inFunc > 0 && stmt.Value != nil && len(c.finalizers) == 0 {
			if emitted, err := c.tryEmitTailCall(stmt); err != nil {
				return err
			} else if emitted {
				return nil
			}
		}
		if c.inFunc > 0 {
			if stmt.Value != nil {
				expected := c.currentReturnType()
				if expected == "void" || expected == "any" {
					expected = ""
				}
				if err := c.compileExpressionWithExpected(stmt.Value, expected); err != nil {
					return err
				}
			} else {
				c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
			}
		} else if stmt.Value != nil {
			if err := c.compileExpression(stmt.Value); err != nil {
				return err
			}
			c.emitAt(OpPop, stmt.Token.Line, stmt.Token.Column)
		}
		if c.inFunc > 0 && len(c.finalizers) > 0 {
			returnSlot = c.allocateLocal()
			c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, returnSlot)
		}
		if err := c.compileActiveFinalizers(stmt.Token.Line, stmt.Token.Column, 0, true); err != nil {
			return err
		}
		if returnSlot >= 0 {
			c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, returnSlot)
		}
		c.emitAt(OpReturn, stmt.Token.Line, stmt.Token.Column)
		return nil
	case *ast.YieldStatement:
		if stmt.Value != nil {
			if err := c.compileExpressionWithExpected(stmt.Value, c.currentYieldType()); err != nil {
				return err
			}
		} else {
			c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
		}
		c.emitAt(OpYield, stmt.Token.Line, stmt.Token.Column)
		// A closed generator leaves at the yield like a bare return, running its finally, with and defer cleanup.
		resume := c.emitJump(OpJumpIfFalse, stmt.Token.Line, stmt.Token.Column)
		if err := c.compileStatement(&ast.ReturnStatement{Token: stmt.Token}); err != nil {
			return err
		}
		c.patchJump(resume)
		return nil
	case *ast.ExpressionStatement:
		if c.tryEmitFusedStringAppendStmt(stmt.Expression) {
			return nil
		}
		if err := c.compileExpression(stmt.Expression); err != nil {
			return err
		}
		c.discardValue(stmt.Expression, stmt.Token.Line, stmt.Token.Column)
		return nil
	default:
		return parityErrorf("bytecode compiler does not support %T yet", stmt)
	}
}

// tryEmitTailCall checks whether `return f(args)` qualifies for tail
// call elimination and, if so, emits an OpTailCall plus the args. Skips
// the OpReturn emission; the tail-called function's eventual OpReturn
// pops the reused frame to the original caller.
//
// Conditions:
//   - The return value is a direct CallExpression with a plain
//     identifier callee resolving to a statically-known function.
//   - The function has no spread / no type args / no decorators.
//   - Args use positional-only (no named args).
//
// Returns true if the tail call was emitted; the caller skips its
// normal compile-then-OpReturn path. Returns false to fall through.
func (c *Compiler) tryEmitTailCall(stmt *ast.ReturnStatement) (bool, error) {
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok {
		return false, nil
	}
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return false, nil
	}
	// Skip when the identifier resolves to a local/global (the call
	// dispatches through a closure value, not a direct function).
	if _, isVar := c.resolveName(ident.Value); isVar {
		return false, nil
	}
	// Skip class instantiation: `Stream(args)` is OpNew + constructor,
	// not a direct function call. The constructor function lives in
	// c.funcs under the class name, but tail-calling it would bypass
	// OpNew and produce an empty value. Case-sensitive: `view(args)`
	// must NOT be treated as construction just because `View` exists.
	if classIndex, isClass := c.classes[strings.ToLower(ident.Value)]; isClass && c.chunk.Classes[classIndex].Name == ident.Value {
		return false, nil
	}
	if _, hasSpread := callSpreadIndex(call.Arguments); hasSpread {
		return false, nil
	}
	if len(call.TypeArguments) > 0 {
		return false, nil
	}
	for _, arg := range call.Arguments {
		if arg.Name != nil {
			return false, nil
		}
	}
	index, orderedArgs, err := c.selectFunctionCall(ident.Value, call.Arguments, 0)
	if err != nil {
		return false, nil
	}
	// TCE only for self-recursion: eliding a different caller's frame destroys its trace entry.
	// A reused frame would drop the defers its earlier calls registered.
	if index != c.currentFuncIndex || c.literalDepth > 0 || c.funcDefers {
		return false, nil
	}
	fn := c.chunk.Functions[index]
	if fn.Async || fn.IsGenerator || fn.Variadic {
		return false, nil
	}
	if fn.SharesParentFrame {
		// Nested functions borrow the enclosing frame's locals; tail
		// calling would release them out from under any in-flight
		// reference.
		return false, nil
	}
	if len(fn.Decorators) > 0 {
		return false, nil
	}
	if len(fn.TypeParameters) > 0 {
		// Generic functions need type-binding inference; skip TCE.
		return false, nil
	}
	if len(orderedArgs) != len(fn.ParamSlots) {
		// Default args or short calls; let the normal path expand them.
		return false, nil
	}
	for _, paramType := range fn.ParamTypes {
		// Restrict TCE to functions whose params validate in O(1).
		// Container types (dict/list/set/Class<T>) require deep walks
		// that the OpCall path amortises but TCE would repeat per
		// iteration of a tail-recursive loop.
		if paramType == "" {
			continue
		}
		if !isPrimitiveTypeForTCE(paramType) {
			return false, nil
		}
	}
	if err := c.compileOrderedArguments(fn, orderedArgs, 0, call.Token.Line, call.Token.Column); err != nil {
		return false, err
	}
	c.emitAt(OpTailCall, stmt.Token.Line, stmt.Token.Column, index, int64(len(orderedArgs)))
	return true, nil
}

func (c *Compiler) tryEmitFusedStringAppendStmt(expr ast.Expression) bool {
	assign, ok := expr.(*ast.AssignmentExpression)
	if !ok {
		return false
	}
	leftIdent, ok := assign.Left.(*ast.Identifier)
	if !ok {
		return false
	}
	resolved, ok := c.resolveName(leftIdent.Value)
	if !ok || resolved.typ != "string" {
		return false
	}
	if resolved.kind != "local" && resolved.kind != "global" {
		return false
	}
	lit, ok := selfStringConstAppendAssignment(leftIdent.Value, assign.Value)
	if !ok {
		return false
	}
	constIdx := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: lit})
	op := OpAppendStringConstStmt
	if resolved.kind == "global" {
		op = OpAppendGlobalStringConstStmt
	}
	c.emitAt(op, assign.Token.Line, assign.Token.Column, resolved.slot, constIdx)
	return true
}

func (c *Compiler) compileWhileStatement(stmt *ast.WhileStatement) error {
	loopStart := len(c.chunk.Instructions)
	exitJump, err := c.compileConditionAndJumpIfFalse(stmt.Condition, stmt.Token.Line, stmt.Token.Column)
	if err != nil {
		return err
	}
	c.loops = append(c.loops, &loopContext{continueTarget: loopStart, finalizerDepth: len(c.finalizers)})
	if err := c.compileBlock(stmt.Body); err != nil {
		c.loops = c.loops[:len(c.loops)-1]
		return err
	}
	loop := c.loops[len(c.loops)-1]
	c.loops = c.loops[:len(c.loops)-1]
	c.emitAt(OpJump, stmt.Token.Line, stmt.Token.Column, int64(loopStart))
	c.patchJump(exitJump)
	for _, jump := range loop.breakJumps {
		c.patchJump(jump)
	}
	return nil
}

func (c *Compiler) compileDestructuringStatement(stmt *ast.DestructuringStatement) error {
	if stmt.Define {
		if err := c.compileExpression(stmt.Value); err != nil {
			return err
		}
	} else if err := c.compileDestructuringValue(stmt.Names, stmt.Keys, stmt.IsList, stmt.Value); err != nil {
		return err
	}
	tempSlot := c.allocateLocal()
	c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, tempSlot)
	if stmt.IsList {
		c.emitAt(OpCheckUnpackLen, stmt.Token.Line, stmt.Token.Column, tempSlot, int64(len(stmt.Names)))
	} else {
		c.emitAt(OpCheckUnpackDict, stmt.Token.Line, stmt.Token.Column, tempSlot)
	}
	for i, name := range stmt.Names {
		c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, tempSlot)
		if stmt.IsList {
			idxConst := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.SmallInt{Value: int64(i)})
			c.emitAt(OpConstant, stmt.Token.Line, stmt.Token.Column, idxConst)
		} else {
			key := name.Value
			if i < len(stmt.Keys) && stmt.Keys[i] != "" {
				key = stmt.Keys[i]
			}
			keyConst := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: key})
			c.emitAt(OpConstant, stmt.Token.Line, stmt.Token.Column, keyConst)
		}
		c.emitAt(OpIndex, stmt.Token.Line, stmt.Token.Column)
		if stmt.Const {
			c.emitAt(OpShallowFreeze, stmt.Token.Line, stmt.Token.Column)
		}
		if stmt.Define {
			if err := c.checkLocalDeclaration(name.Value, false); err != nil {
				return err
			}
			if c.inGlobalScope() {
				slot := c.globalSlot(name.Value)
				c.globalTypes[name.Value] = "any"
				c.markGlobalInitialized(name.Value)
				c.emitAt(OpDefineGlobal, stmt.Token.Line, stmt.Token.Column, slot)
			} else {
				c.emitLocalDeclaration(name.Value, "any", nil, stmt.Token.Line, stmt.Token.Column)
			}
		} else {
			if err := c.emitDestructuredStore(name.Value, stmt.Token.Line, stmt.Token.Column); err != nil {
				return err
			}
		}
	}
	return nil
}

// emitDestructuredStore writes the value on top of the stack to an existing binding, leaving the stack as before it was pushed.
func (c *Compiler) emitDestructuredStore(name string, line, column int) error {
	resolved, ok := c.resolveName(name)
	if !ok {
		return c.unknownNameError(name)
	}
	c.emitTypedVariableCheck(resolved.declared, nil, line, column)
	if resolved.kind == "local" {
		c.emitAt(OpSetLocal, line, column, resolved.slot)
	} else {
		c.emitAt(OpSetGlobal, line, column, resolved.slot)
	}
	c.markDiscarded()
	return nil
}

// compileDestructuringValue compiles each literal element against its target's declared type, as a plain assignment does.
func (c *Compiler) compileDestructuringValue(names []*ast.Identifier, keys []string, isList bool, value ast.Expression) error {
	targets := ast.DestructuringTargetsByElement(names, keys, isList, value)
	if targets == nil {
		return c.compileExpression(value)
	}
	element := func(expr ast.Expression) error {
		expected := ""
		if target, ok := targets[expr]; ok {
			if resolved, ok := c.resolveName(target.Value); ok && resolved.declared != nil {
				if expected = c.bytecodeTypeName(resolved.declared); expected == "any" {
					expected = ""
				}
			}
		}
		return c.compileExpressionWithExpected(expr, expected)
	}
	if list, ok := value.(*ast.ListLiteral); ok {
		for _, expr := range list.Elements {
			if err := element(expr); err != nil {
				return err
			}
		}
		c.emitAt(OpBuildList, list.Token.Line, list.Token.Column, int64(len(list.Elements)))
		return nil
	}
	dict := value.(*ast.DictLiteral)
	if len(dict.Entries) == 0 {
		return c.compileExpression(dict)
	}
	operands := make([]int64, 0, 1+2*len(dict.Entries))
	operands = append(operands, int64(len(dict.Entries)))
	for _, entry := range dict.Entries {
		if err := element(entry.Value); err != nil {
			return err
		}
		key := runtime.String{Value: entry.Key.(*ast.StringLiteral).Value}
		operands = append(operands, c.addConstant(key), c.addConstant(runtime.String{Value: native.DictKey(key)}))
	}
	c.emitAt(OpBuildDictConstKeys, dict.Token.Line, dict.Token.Column, operands...)
	return nil
}

func (c *Compiler) compileForStatement(stmt *ast.ForStatement) error {
	if stmt.Iterable != nil {
		return c.compileForInStatement(stmt)
	}
	c.pushScope()
	defer c.popScope()
	if stmt.Init != nil {
		if err := c.compileStatement(stmt.Init); err != nil {
			return err
		}
	}
	loopStart := len(c.chunk.Instructions)
	exitJump := -1
	if stmt.Condition != nil {
		jp, err := c.compileConditionAndJumpIfFalse(stmt.Condition, stmt.Token.Line, stmt.Token.Column)
		if err != nil {
			return err
		}
		exitJump = jp
	}
	c.loops = append(c.loops, &loopContext{continueTarget: -1, finalizerDepth: len(c.finalizers)})
	if err := c.compileBlock(stmt.Body); err != nil {
		c.loops = c.loops[:len(c.loops)-1]
		return err
	}
	loop := c.loops[len(c.loops)-1]
	c.loops = c.loops[:len(c.loops)-1]
	updateStart := len(c.chunk.Instructions)
	c.patchLoopContinues(loop, updateStart)
	if stmt.Update != nil {
		if err := c.compileStatement(stmt.Update); err != nil {
			return err
		}
	}
	c.emitAt(OpJump, stmt.Token.Line, stmt.Token.Column, int64(loopStart))
	if exitJump >= 0 {
		c.patchJump(exitJump)
	}
	for _, jump := range loop.breakJumps {
		c.patchJump(jump)
	}
	return nil
}

func (c *Compiler) compileForInStatement(stmt *ast.ForStatement) error {
	names := stmt.VarNames
	if len(names) == 0 && stmt.VarName != nil {
		names = []*ast.Identifier{stmt.VarName}
	}
	if len(names) == 0 {
		return fmt.Errorf("for-in loop has no loop variable")
	}
	c.pushScope()
	defer c.popScope()

	c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
	valueSlot := c.allocateLocal()
	c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, valueSlot)
	if rng, ok := stmt.Iterable.(*ast.RangeExpression); ok {
		// A range literal goes straight to its iterator.
		if err := c.compileRangeOperands(rng); err != nil {
			return err
		}
		exclusive := int64(0)
		if rng.Exclusive {
			exclusive = 1
		}
		c.emitAt(OpForRangeIter, stmt.Token.Line, stmt.Token.Column, exclusive)
	} else {
		if err := c.compileExpression(stmt.Iterable); err != nil {
			return err
		}
		c.emitAt(OpIterInit, stmt.Token.Line, stmt.Token.Column)
	}
	iterSlot := c.allocateLocal()
	c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, iterSlot)

	loopRef := c.resolvedDeclarationType(stmt.VarType)
	targetSlots := make([]int64, 0, len(names))
	for _, name := range names {
		c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
		slot := c.defineTypedLocal(name.Value, c.loopVarStaticType(stmt.VarType), loopRef)
		c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, slot)
		targetSlots = append(targetSlots, slot)
	}
	elementProven := len(names) == 1 && loopRef != nil && c.provenLoopElementType(stmt.Iterable) != "" && c.staticTypeProven(c.bytecodeTypeNameForParam(loopRef, nil), c.provenLoopElementType(stmt.Iterable))

	loopStart := len(c.chunk.Instructions)
	nextJump := c.emitJump(OpIterNext, stmt.Token.Line, stmt.Token.Column)
	c.chunk.Instructions[nextJump].Operands = append(c.chunk.Instructions[nextJump].Operands, iterSlot, valueSlot)
	if LoopBodyCapturesVariables(stmt) {
		for _, slot := range targetSlots {
			c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
			c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, slot)
		}
	}
	if len(targetSlots) == 1 {
		c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, valueSlot)
		c.emitTypedAssert(loopRef, elementProven, stmt.Token.Line, stmt.Token.Column)
		c.emitAt(OpSetLocal, stmt.Token.Line, stmt.Token.Column, targetSlots[0])
		c.markDiscarded()
	} else {
		comprehension := int64(0)
		if stmt.Comprehension {
			comprehension = 1
		}
		operands := append([]int64{valueSlot, comprehension}, targetSlots...)
		c.emitAt(OpUnpackList, stmt.Token.Line, stmt.Token.Column, operands...)
		if loopRef != nil {
			for _, slot := range targetSlots {
				c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, slot)
				c.emitTypedAssert(loopRef, false, stmt.Token.Line, stmt.Token.Column)
				c.emitAt(OpPop, stmt.Token.Line, stmt.Token.Column)
			}
		}
	}

	c.loops = append(c.loops, &loopContext{continueTarget: loopStart, iterSlot: iterSlot, hasIterSlot: true, finalizerDepth: len(c.finalizers)})
	c.pushFinalizer(finalizerContext{iterSlot: iterSlot, hasIterSlot: true})
	if err := c.compileBlock(stmt.Body); err != nil {
		c.popFinalizer()
		c.loops = c.loops[:len(c.loops)-1]
		return err
	}
	c.popFinalizer()
	loop := c.loops[len(c.loops)-1]
	c.loops = c.loops[:len(c.loops)-1]
	c.emitAt(OpJump, stmt.Token.Line, stmt.Token.Column, int64(loopStart))
	c.patchJump(nextJump)
	c.emitAt(OpIterClose, stmt.Token.Line, stmt.Token.Column, iterSlot)
	for _, jump := range loop.breakJumps {
		c.patchJump(jump)
	}
	return nil
}

func (c *Compiler) compileFunctionStatement(stmt *ast.FunctionStatement) error {
	return c.compileFunction(stmt, stmt.Name.Value, "")
}

func (c *Compiler) compileFunction(stmt *ast.FunctionStatement, name string, receiverName string) error {
	return c.compileFunctionWithPrologue(stmt, name, receiverName, nil)
}

func (c *Compiler) currentClassTypeParams() []string {
	if c.defaultOwner != nil {
		return typeParameterNames(c.defaultOwner.Generics)
	}
	if len(c.classStack) == 0 {
		return nil
	}
	classIndex := c.classStack[len(c.classStack)-1]
	if classIndex < 0 || int(classIndex) >= len(c.chunk.Classes) {
		return nil
	}
	return c.chunk.Classes[classIndex].TypeParameters
}

// castClassTypeParams lists the enclosing class's type parameters named in a cast target; unbound (a raw instance) they cast as any.
func (c *Compiler) castClassTypeParams(ref *ast.TypeRef) string {
	classParams := c.currentClassTypeParams()
	if len(classParams) == 0 {
		return ""
	}
	var own []string
	if idx := c.currentFuncIndex; idx >= 0 && int(idx) < len(c.chunk.Functions) {
		own = c.chunk.Functions[idx].TypeParameters
		if n := len(own) - len(classParams); n >= 0 && slices.Equal(own[n:], classParams) {
			own = own[:n]
		}
	}
	var names []string
	var walk func(*ast.TypeRef)
	walk = func(ref *ast.TypeRef) {
		if ref == nil {
			return
		}
		if slices.Contains(classParams, ref.Name) && !slices.Contains(own, ref.Name) && !slices.Contains(names, ref.Name) {
			names = append(names, ref.Name)
		}
		walk(ref.Left)
		walk(ref.Right)
		for _, arg := range ref.Arguments {
			walk(arg)
		}
	}
	walk(ref)
	return strings.Join(names, ",")
}

func (c *Compiler) currentClassTypeParamConstraintExprs() []string {
	if c.defaultOwner != nil {
		return typeParamConstraintExprs(c.defaultOwner.Generics)
	}
	if len(c.classStack) == 0 {
		return nil
	}
	classIndex := c.classStack[len(c.classStack)-1]
	if classIndex < 0 || int(classIndex) >= len(c.chunk.Classes) {
		return nil
	}
	return c.chunk.Classes[classIndex].TypeParamConstraintExprs
}

// typeParamOwner names the declarer of an in-scope type parameter for unbound-use errors; "" when only captured from an enclosing function.
func (c *Compiler) typeParamOwner(name string) (string, bool) {
	if idx := c.currentFuncIndex; idx >= 0 && int(idx) < len(c.chunk.Functions) {
		fn := c.chunk.Functions[idx]
		for _, param := range fn.TypeParameters {
			if param == name {
				return argbinding.DisplayName(fn.Name), true
			}
		}
		for _, param := range fn.OuterTypeParameters {
			if param == name {
				return "", true
			}
		}
	}
	for _, param := range c.currentClassTypeParams() {
		if param == name {
			return c.chunk.Classes[c.classStack[len(c.classStack)-1]].Name, true
		}
	}
	return "", false
}

func (c *Compiler) enclosingTypeParameters() []string {
	var names []string
	if idx := c.currentFuncIndex; idx >= 0 && int(idx) < len(c.chunk.Functions) {
		fn := c.chunk.Functions[idx]
		names = append(names, fn.TypeParameters...)
		names = append(names, fn.OuterTypeParameters...)
	}
	return append(names, c.currentClassTypeParams()...)
}

func (c *Compiler) compileFunctionWithPrologue(stmt *ast.FunctionStatement, name string, receiverName string, prologue func() error) error {
	/* Static methods compile through the same body pipeline as regular
	 * methods - they just skip the implicit `this` receiver. The
	 * caller is responsible for passing `receiverName = ""` for
	 * statics, and for registering the resulting function index
	 * under `class.StaticMethods` rather than `class.Methods` (see
	 * compileClassStatement). */
	nestedStatement := c.blockScoped() && receiverName == "" && !strings.Contains(name, ".")
	var index int64
	if nestedStatement {
		index = c.declareFunction(fmt.Sprintf("<nested:%d>", len(c.chunk.Functions)))
		c.chunk.Functions[index].Name = name
	} else {
		index = c.nextFunctionIndex(name)
	}
	var captures []struct {
		name     string
		slot     int64
		declared *ast.TypeRef
	}
	var callableSlot int64
	if nestedStatement {
		if err := c.checkLocalDeclaration(name, true); err != nil {
			return err
		}
		b, exists := c.scopes[len(c.scopes)-1][name]
		forwardSlot, forward := c.forwardFuncs[len(c.scopes)-1][name]
		switch {
		case !exists && forward:
			callableSlot = forwardSlot
			c.scopes[len(c.scopes)-1][name] = binding{kind: "local", slot: forwardSlot, typ: "callable"}
		case !exists || b.deleted:
			c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
			callableSlot = c.emitLocalDeclaration(name, "callable", nil, stmt.Token.Line, stmt.Token.Column)
		default:
			callableSlot = b.slot
		}
		b = c.scopes[len(c.scopes)-1][name]
		b.functionDeclaration = true
		c.scopes[len(c.scopes)-1][name] = b
		scanner := newFreeVarSet(stmt.Parameters)
		scanner.scanFunction(stmt.Parameters, stmt.Body)
		c.captureReflectLocals(scanner)
		scanner.free[name] = true
		for free := range scanner.free {
			if b, ok := c.resolveNameOrForward(free); ok && b.kind == "local" {
				captures = append(captures, struct {
					name     string
					slot     int64
					declared *ast.TypeRef
				}{free, b.slot, b.declared})
			}
		}
		sort.Slice(captures, func(i, j int) bool { return captures[i].name < captures[j].name })
	}
	skipJump := c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column)
	entry := int64(len(c.chunk.Instructions))
	c.pushScope()
	c.pushFunctionLocals()
	paramSlots := make([]int64, 0, len(stmt.Parameters))
	var constSlots []int64
	paramNames := make([]string, 0, len(stmt.Parameters))
	paramDisplayNames := make([]string, 0, len(stmt.Parameters))
	paramTypes := make([]string, 0, len(stmt.Parameters))
	paramDisplayTypes := make([]string, 0, len(stmt.Parameters))
	paramDecorators := make([][]runtime.DecoratorMetadata, 0, len(stmt.Parameters))
	defaultConstants := make([]int64, 0, len(stmt.Parameters))
	for _, capture := range captures {
		paramSlots = append(paramSlots, c.defineTypedLocal(capture.name, "", capture.declared))
		paramNames = append(paramNames, capture.name)
		paramDisplayNames = append(paramDisplayNames, capture.name)
		paramTypes = append(paramTypes, "")
		paramDisplayTypes = append(paramDisplayTypes, "any")
		paramDecorators = append(paramDecorators, nil)
		defaultConstants = append(defaultConstants, -1)
	}
	c.chunk.Functions[index].UpvalueCount = int64(len(captures))
	if receiverName != "" {
		paramNames = append(paramNames, strings.ToLower(receiverName))
		paramDisplayNames = append(paramDisplayNames, receiverName)
		paramSlots = append(paramSlots, c.defineLocalWithType(receiverName, ""))
		paramTypes = append(paramTypes, "")
		paramDisplayTypes = append(paramDisplayTypes, "any")
		paramDecorators = append(paramDecorators, nil)
		defaultConstants = append(defaultConstants, -1)
	}
	allTypeParams := append(typeParameterNames(stmt.Generics), c.currentClassTypeParams()...)
	allTypeParamConstraintExprs := append(typeParamConstraintExprs(stmt.Generics), c.currentClassTypeParamConstraintExprs()...)
	preParams := maps.Clone(c.scopes[len(c.scopes)-1])
	var computed []computedDefault
	for _, param := range stmt.Parameters {
		if param.Name == nil {
			c.popFunctionLocals()
			c.popScope()
			return fmt.Errorf("function parameter has no name")
		}
		paramNames = append(paramNames, strings.ToLower(param.Name.Value))
		paramDisplayNames = append(paramDisplayNames, param.Name.Value)
		paramType := c.bytecodeTypeNameForParam(param.Type, allTypeParams)
		paramSlot := c.defineTypedLocal(param.Name.Value, c.bytecodeTypeName(param.Type), c.parameterDeclaredType(param))
		c.markParamChecked(param)
		paramSlots = append(paramSlots, paramSlot)
		if param.Const {
			constSlots = append(constSlots, paramSlot)
		}
		paramTypes = append(paramTypes, paramType)
		paramDisplayTypes = append(paramDisplayTypes, c.declaredTypeName(param.Type))
		paramDecs, err := c.decoratorsMetadata(param.Decorators, "parameter", 0)
		if err != nil {
			c.popFunctionLocals()
			c.popScope()
			return err
		}
		paramDecorators = append(paramDecorators, paramDecs)
		if param.Default == nil {
			defaultConstants = append(defaultConstants, -1)
			continue
		}
		defaultIndex, isComputed := c.parameterDefaultConstant(param.Default, param.Type)
		if isComputed {
			computed = append(computed, computedDefault{paramIndex: len(paramSlots) - 1, slot: paramSlot, expr: param.Default})
		}
		defaultConstants = append(defaultConstants, defaultIndex)
	}
	c.chunk.Functions[index].TypeParameters = allTypeParams
	if c.defaultOwner != nil && receiverName != "" {
		c.chunk.Functions[index].DefaultOwner = c.defaultOwner.Name.Value
		c.chunk.Functions[index].DefaultTypeParams = typeParameterNames(c.defaultOwner.Generics)
	}
	c.chunk.Functions[index].TypeParamConstraintExprs = allTypeParamConstraintExprs
	c.chunk.Functions[index].Doc = stmt.Doc
	c.chunk.Functions[index].Entry = entry
	c.chunk.Functions[index].DefLine = int64(stmt.Token.Line)
	c.chunk.Functions[index].DefColumn = int64(stmt.Token.Column)
	c.chunk.Functions[index].ParamNames = paramNames
	c.chunk.Functions[index].ParamDisplayNames = paramDisplayNames
	c.chunk.Functions[index].ParamSlots = paramSlots
	c.chunk.Functions[index].ParamTypes = paramTypes
	c.signatureCompiled[index] = true
	c.chunk.Functions[index].ParamDisplayTypes = paramDisplayTypes
	c.chunk.Functions[index].ParamDecorators = paramDecorators
	c.chunk.Functions[index].ReturnType = c.bytecodeReturnType(stmt.ReturnType)
	c.chunk.Functions[index].ReturnCheckType = c.bytecodeReturnCheckType(stmt.ReturnType)
	c.chunk.Functions[index].DefaultConstants = defaultConstants
	c.chunk.Functions[index].IsGenerator = ast.BlockContainsYield(stmt.Body)
	target := "function"
	if receiverName != "" {
		target = "method"
	} else if strings.Contains(name, ".") {
		target = "staticMethod"
	}
	dec, err := c.decoratorsMetadata(stmt.Decorators, target, int64(len(c.chunk.Functions[index].Decorators)))
	if err != nil {
		return err
	}
	c.chunk.Functions[index].Decorators = dec
	if n := len(stmt.Parameters); n > 0 && stmt.Parameters[n-1].Variadic {
		c.chunk.Functions[index].Variadic = true
	}
	c.chunk.Functions[index].Async = stmt.Async && !c.chunk.Functions[index].IsGenerator
	if nestedStatement {
		c.chunk.Functions[index].OuterTypeParameters = c.enclosingTypeParameters()
	}
	c.inFunc++
	c.returnTypes = append(c.returnTypes, c.chunk.Functions[index].ReturnType)
	c.yieldTypes = append(c.yieldTypes, c.yieldTypeFor(stmt.ReturnType))
	defer func() { c.yieldTypes = c.yieldTypes[:len(c.yieldTypes)-1] }()
	// Isolate finalizers so a `return` here emits only this function's, not an
	// enclosing for-loop's iterator close (whose slot lives in another frame).
	savedLoops, savedFinalizers := c.loops, c.finalizers
	c.loops, c.finalizers = nil, nil
	savedFuncIndex, savedLiteralDepth, savedDefers := c.currentFuncIndex, c.literalDepth, c.funcDefers
	c.currentFuncIndex, c.literalDepth, c.funcDefers = index, 0, ast.BlockContainsDefer(stmt.Body)
	defer func() {
		c.loops, c.finalizers = savedLoops, savedFinalizers
		c.currentFuncIndex, c.literalDepth, c.funcDefers = savedFuncIndex, savedLiteralDepth, savedDefers
	}()
	if prologue != nil {
		if err := prologue(); err != nil {
			c.inFunc--
			c.returnTypes = c.returnTypes[:len(c.returnTypes)-1]
			c.popFunctionLocals()
			c.popScope()
			return err
		}
	}
	c.chunk.Functions[index].ParameterEntry = int64(len(c.chunk.Instructions))
	if err := c.compileComputedDefaults(index, stmt.Parameters, computed, preParams); err != nil {
		c.inFunc--
		c.returnTypes = c.returnTypes[:len(c.returnTypes)-1]
		c.popFunctionLocals()
		c.popScope()
		return err
	}
	for _, slot := range constSlots {
		c.emitAt(OpFreezeLocal, stmt.Token.Line, stmt.Token.Column, slot)
	}
	if len(stmt.Decorators) > 0 {
		c.emitAt(OpBindCollectionParams, stmt.Token.Line, stmt.Token.Column, index)
	} else {
		c.emitCollectionParameterBindings(index, stmt.Parameters, stmt.Token.Line, stmt.Token.Column)
	}
	if err := c.compileBlock(stmt.Body); err != nil {
		c.inFunc--
		c.returnTypes = c.returnTypes[:len(c.returnTypes)-1]
		c.popFunctionLocals()
		c.popScope()
		return err
	}
	c.emitConstant(runtime.Null{}, stmt.Token.Line, stmt.Token.Column)
	c.emitAt(OpReturn, stmt.Token.Line, stmt.Token.Column)
	c.chunk.Functions[index].LocalCount = c.popFunctionLocals()
	c.inFunc--
	c.returnTypes = c.returnTypes[:len(c.returnTypes)-1]
	c.popScope()
	c.patchJump(skipJump)
	if !c.blockScoped() && receiverName == "" && !strings.Contains(name, ".") && len(c.chunk.Functions[index].Decorators) > 0 {
		c.chunk.Functions[index].SourceOrderDecorated = true
		c.emitAt(OpDecorateFunction, stmt.Token.Line, stmt.Token.Column, index)
	}
	if nestedStatement {
		operands := []int64{index, int64(len(captures))}
		for _, capture := range captures {
			operands = append(operands, capture.slot)
		}
		c.emitAt(OpMakeClosure, stmt.Token.Line, stmt.Token.Column, operands...)
		c.emitAt(OpBindFunction, stmt.Token.Line, stmt.Token.Column, callableSlot, index)
	}

	return nil
}

func (c *Compiler) compileSimpleStatement(stmt *ast.SimpleStatement) error {
	switch stmt.Kind {
	case "break":
		if len(c.loops) == 0 {
			return fmt.Errorf("break is only supported inside bytecode loops")
		}
		if err := c.compileActiveFinalizers(stmt.Token.Line, stmt.Token.Column, c.loops[len(c.loops)-1].finalizerDepth, true); err != nil {
			return err
		}
		jump := c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column)
		current := len(c.loops) - 1
		c.loops[current].breakJumps = append(c.loops[current].breakJumps, jump)
		return nil
	case "continue":
		if len(c.loops) == 0 {
			return fmt.Errorf("continue is only supported inside bytecode loops")
		}
		if err := c.compileActiveFinalizers(stmt.Token.Line, stmt.Token.Column, c.loops[len(c.loops)-1].finalizerDepth, false); err != nil {
			return err
		}
		current := len(c.loops) - 1
		if c.loops[current].continueTarget >= 0 {
			c.emitAt(OpJump, stmt.Token.Line, stmt.Token.Column, int64(c.loops[current].continueTarget))
			return nil
		}
		jump := c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column)
		c.loops[current].continueJumps = append(c.loops[current].continueJumps, jump)
		return nil
	case "defer":
		return c.compileDeferStatement(stmt)
	case "throw":
		if stmt.Value == nil {
			return fmt.Errorf("throw expects a value")
		}
		if err := c.compileExpression(stmt.Value); err != nil {
			return err
		}
		c.emitAt(OpThrow, stmt.Token.Line, stmt.Token.Column)
		return nil
	default:
		return parityErrorf("bytecode compiler does not support %s statements yet", stmt.Kind)
	}
}

func (c *Compiler) compileTryStatement(stmt *ast.TryStatement) error {
	handlerJump := c.emitJump(OpPushExceptionHandler, stmt.Token.Line, stmt.Token.Column)
	c.pushFinalizer(finalizerContext{body: stmt.Finally, popHandler: true})
	if err := c.compileBlock(stmt.Body); err != nil {
		c.popFinalizer()
		return err
	}
	c.popFinalizer()
	c.emitAt(OpPopExceptionHandler, stmt.Token.Line, stmt.Token.Column)
	normalJump := c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column)
	c.patchJump(handlerJump)
	catchHandlerJump := -1
	if stmt.Finally != nil && len(stmt.Catches) > 0 {
		// Exceptions from catch bodies must still pass through finally.
		catchHandlerJump = c.emitJump(OpPushExceptionHandler, stmt.Token.Line, stmt.Token.Column)
	}
	catchEndJumps := []int{}
	for _, catch := range stmt.Catches {
		nextCatchJump := c.emitJump(OpCatch, stmt.Token.Line, stmt.Token.Column)
		typeIndex := int64(-1)
		if catch.Type != nil {
			typeIndex = int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: c.qualifyFromImports(catch.Type).String()})
		}
		slot := int64(-1)
		c.pushScope()
		if catch.Name != nil {
			slot = c.defineLocal(catch.Name.Value)
		}
		c.chunk.Instructions[nextCatchJump].Operands = append(c.chunk.Instructions[nextCatchJump].Operands, typeIndex, slot)
		c.pushFinalizer(finalizerContext{body: stmt.Finally, popHandler: catchHandlerJump >= 0})
		// The body is its own scope so it may redeclare the catch variable, as on the evaluator.
		err := c.compileBlock(catch.Body)
		c.popFinalizer()
		c.popScope()
		if err != nil {
			return err
		}
		if catchHandlerJump >= 0 {
			c.emitAt(OpPopExceptionHandler, stmt.Token.Line, stmt.Token.Column)
		}
		catchEndJumps = append(catchEndJumps, c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column))
		c.patchJump(nextCatchJump)
	}
	if catchHandlerJump >= 0 {
		c.emitAt(OpPopExceptionHandler, stmt.Token.Line, stmt.Token.Column)
		c.patchJump(catchHandlerJump)
	}
	if stmt.Finally != nil {
		if err := c.compileRethrowingCleanup(stmt.Token.Line, stmt.Token.Column, func() error {
			return c.compileBlock(stmt.Finally)
		}); err != nil {
			return err
		}
	} else {
		c.emitAt(OpRethrow, stmt.Token.Line, stmt.Token.Column)
	}
	handledOrNormalTarget := len(c.chunk.Instructions)
	c.chunk.Instructions[normalJump].Operands[0] = int64(handledOrNormalTarget)
	for _, jump := range catchEndJumps {
		c.chunk.Instructions[jump].Operands[0] = int64(handledOrNormalTarget)
	}
	if stmt.Finally != nil {
		if err := c.compileBlock(stmt.Finally); err != nil {
			return err
		}
	}
	return nil
}

// claimScopedImportType records what a type name imported inside a body stands for, unless the file already uses the name for something else.
func (c *Compiler) claimScopedImportType(local, qualified string) bool {
	key := strings.ToLower(local)
	_, isClass := c.classes[key]
	_, isInterface := c.interfaces[key]
	_, isEnum := c.enums[key]
	_, isAlias := c.typeAliases[key]
	if isClass || isInterface || isEnum || isAlias {
		return false
	}
	if known, taken := c.importedTypeName(local); taken {
		return known == qualified
	}
	c.scopedImportTypes[local] = qualified
	return true
}

func (c *Compiler) recordTypeImport(local, qualified string) {
	if c.chunk.FromImports == nil {
		c.chunk.FromImports = map[string]string{}
	}
	c.chunk.FromImports[local] = qualified
}

func (c *Compiler) importedTypeName(name string) (string, bool) {
	if qualified, ok := c.fromImports[name]; ok {
		return qualified, true
	}
	qualified, ok := c.scopedImportTypes[name]
	return qualified, ok
}

// qualifyFromImports spells from-imported names by their declaring module so an alias matches at runtime.
func (c *Compiler) qualifyFromImports(ref *ast.TypeRef) *ast.TypeRef {
	out := cloneTypeRef(ref)
	var walk func(*ast.TypeRef)
	walk = func(r *ast.TypeRef) {
		if r == nil {
			return
		}
		if qual, ok := c.importedTypeName(r.Name); ok && r.Operator == "" {
			r.Name = qual
		}
		for _, arg := range r.Arguments {
			walk(arg)
		}
		walk(r.Left)
		walk(r.Right)
	}
	walk(out)
	return out
}

// Keep the escaping error in a local: catches inside cleanup use pendingThrow too.
func (c *Compiler) compileRethrowingCleanup(line, column int, cleanup func() error) error {
	c.pushScope()
	defer c.popScope()
	saved := c.allocateLocal()
	skip := c.emitJump(OpCatch, line, column)
	c.chunk.Instructions[skip].Operands = append(c.chunk.Instructions[skip].Operands, -1, saved)
	if err := cleanup(); err != nil {
		return err
	}
	c.emitAt(OpGetLocal, line, column, saved)
	c.emitAt(OpThrow, line, column)
	c.patchJump(skip)
	c.emitAt(OpRethrow, line, column)
	return nil
}

// compileWithStatement emits bytecode for `with (expr) { ... }`
// and `with (name = expr) { ... }`. The resource value is stored
// in a hidden local slot so the cleanup epilogue can locate it
// regardless of how the block exits (normal completion, return,
// break, continue, or exception). Cleanup invokes __exit__ if the
// class defines it, else the class destructor.
func (c *Compiler) compileWithStatement(stmt *ast.WithStatement) error {
	c.pushScope()
	defer c.popScope()
	if err := c.compileExpression(stmt.Value); err != nil {
		return err
	}
	hiddenSlot := c.allocateLocal()
	c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, hiddenSlot)
	c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, hiddenSlot)
	c.emitAt(OpWithEnter, stmt.Token.Line, stmt.Token.Column)
	if stmt.Name != nil {
		nameSlot := c.defineLocal(stmt.Name.Value)
		c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, nameSlot)
	} else {
		c.emitAt(OpPop, stmt.Token.Line, stmt.Token.Column)
	}
	handlerJump := c.emitJump(OpPushExceptionHandler, stmt.Token.Line, stmt.Token.Column)
	c.pushFinalizer(finalizerContext{popHandler: true, hasWithCleanup: true, withSlot: hiddenSlot})
	if err := c.compileBlock(stmt.Body); err != nil {
		c.popFinalizer()
		return err
	}
	c.popFinalizer()
	c.emitAt(OpPopExceptionHandler, stmt.Token.Line, stmt.Token.Column)
	c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, hiddenSlot)
	c.emitAt(OpWithExit, stmt.Token.Line, stmt.Token.Column)
	normalJump := c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column)
	c.patchJump(handlerJump)
	if err := c.compileRethrowingCleanup(stmt.Token.Line, stmt.Token.Column, func() error {
		c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, hiddenSlot)
		c.emitAt(OpWithExit, stmt.Token.Line, stmt.Token.Column)
		return nil
	}); err != nil {
		return err
	}
	c.patchJump(normalJump)
	return nil
}

// compileDelStatement emits OpDel for `del x`. The opcode takes
// two operands: the slot index and a kind flag (0 = local,
// 1 = global). Other kinds are rejected at compile time.
func (c *Compiler) compileDelStatement(stmt *ast.DelStatement) error {
	if stmt.Target == nil {
		return fmt.Errorf("del requires an identifier")
	}
	// del operates on variables; declarations are rejected so both backends agree.
	if c.isDeclaredNonVariable(stmt.Target.Value) {
		return fmt.Errorf("cannot del %q: del operates on variables, not declarations", stmt.Target.Value)
	}
	resolved, ok := c.resolveName(stmt.Target.Value)
	if !ok {
		return fmt.Errorf("del: unknown identifier %q", stmt.Target.Value)
	}
	switch resolved.kind {
	case "local":
		c.emitAt(OpDel, stmt.Token.Line, stmt.Token.Column, resolved.slot, 0)
		for i := len(c.scopes) - 1; i >= 1; i-- {
			if entry, ok := c.scopes[i][stmt.Target.Value]; ok {
				entry.deleted = true
				c.scopes[i][stmt.Target.Value] = entry
				break
			}
		}
	case "global":
		c.emitAt(OpDel, stmt.Token.Line, stmt.Token.Column, resolved.slot, 1)
	default:
		return fmt.Errorf("del: unsupported binding kind for %q", stmt.Target.Value)
	}
	return nil
}

func (c *Compiler) isDeclaredNonVariable(name string) bool {
	return c.declaredDecls[name]
}

func (c *Compiler) compileDeferStatement(stmt *ast.SimpleStatement) error {
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok {
		return fmt.Errorf("bytecode compiler only supports deferring calls, not %T; use --disable-vm to run with the tree-walking evaluator", stmt.Value)
	}
	c.recordCallee(stmt.Token.Line, stmt.Token.Column, call.Callee)
	// Plain identifier call: defer someFunc(args)
	if ident, ok := call.Callee.(*ast.Identifier); ok {
		if c.namesLocalClass(ident.Value) {
			return c.compileDeferThunk(stmt, call)
		}
		if _, hasSpread := callSpreadIndex(call.Arguments); hasSpread {
			return c.compileDeferIdentifierSpread(stmt, call, ident)
		}
		index, orderedArgs, err := c.selectFunctionCall(ident.Value, call.Arguments, 0)
		if err == nil {
			if err := c.compileOrderedArguments(c.chunk.Functions[index], orderedArgs, 0, stmt.Token.Line, stmt.Token.Column); err != nil {
				return err
			}
			c.emitAt(OpDeferFuncCall, stmt.Token.Line, stmt.Token.Column, index, int64(len(orderedArgs)))
			return nil
		}
		// Fall back to a variable holding a callable (closure/lambda).
		if resolved, isVar := c.resolveName(ident.Value); isVar {
			if resolved.kind == "local" {
				c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, resolved.slot)
			} else {
				c.emitAt(OpGetGlobal, stmt.Token.Line, stmt.Token.Column, resolved.slot)
			}
			hasNamedArgs := false
			for _, arg := range call.Arguments {
				if arg.Name != nil {
					hasNamedArgs = true
				}
				if err := c.compileExpression(arg.Value); err != nil {
					return err
				}
			}
			if !hasNamedArgs {
				c.emitAt(OpDeferCallableCall, stmt.Token.Line, stmt.Token.Column, int64(len(call.Arguments)))
				return nil
			}
			operands := []int64{int64(len(call.Arguments))}
			for _, arg := range call.Arguments {
				operands = append(operands, c.argNameIndex(arg))
			}
			c.emitAt(OpDeferCallableCallNamed, stmt.Token.Line, stmt.Token.Column, operands...)
			return nil
		}
		return fmt.Errorf("defer: %w", err)
	}
	module, name, ok := selectorName(call.Callee)
	if !ok {
		// Nested selector (e.g. m.Class.staticMethod): defer via a thunk that runs the call verbatim.
		return c.compileDeferThunk(stmt, call)
	}
	// A user-module-qualified call (m.func / cross-module static) is not an instance method; defer it through the regular cross-module call path via a thunk.
	if c.sourceModuleAliases[module] {
		return c.compileDeferThunk(stmt, call)
	}
	// If the selector object resolves to a variable it's a method call, not a module call.
	if resolved, isVar := c.resolveName(module); isVar {
		if resolved.kind == "local" {
			c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, resolved.slot)
		} else {
			c.emitAt(OpGetGlobal, stmt.Token.Line, stmt.Token.Column, resolved.slot)
		}
		if _, hasSpread := callSpreadIndex(call.Arguments); hasSpread {
			meta, err := c.compileSpreadCallArguments(call.Arguments)
			if err != nil {
				return err
			}
			nameIndex := int64(len(c.chunk.Constants))
			c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: name})
			operands := append([]int64{nameIndex, int64(len(call.Arguments))}, meta...)
			c.emitAt(OpDeferMethodCallSpread, stmt.Token.Line, stmt.Token.Column, operands...)
			return nil
		}
		hasNamedArgs := false
		for _, arg := range call.Arguments {
			if arg.Name != nil {
				hasNamedArgs = true
			}
			if err := c.compileExpression(arg.Value); err != nil {
				return err
			}
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: name})
		if !hasNamedArgs {
			c.emitAt(OpDeferMethodCall, stmt.Token.Line, stmt.Token.Column, nameIndex, int64(len(call.Arguments)))
			return nil
		}
		operands := []int64{nameIndex, int64(len(call.Arguments))}
		for _, arg := range call.Arguments {
			operands = append(operands, c.argNameIndex(arg))
		}
		c.emitAt(OpDeferMethodCallNamed, stmt.Token.Line, stmt.Token.Column, operands...)
		return nil
	}
	// Resolve any `import path as natpath` alias to its canonical name before dispatching (unaliased calls map to themselves).
	canonical := c.canonicalModule(module)
	// Keep dedicated opcodes for io.print/println (they write to stdout directly).
	if canonical == "io" && (name == "println" || name == "print" || name == "stdoutWrite") && len(call.Arguments) == 1 && call.Arguments[0].Name == nil && !call.Arguments[0].Spread {
		if err := c.compileExpression(call.Arguments[0].Value); err != nil {
			return err
		}
		switch name {
		case "println":
			c.emitAt(OpDeferPrintln, stmt.Token.Line, stmt.Token.Column)
			return nil
		case "print":
			c.emitAt(OpDeferPrint, stmt.Token.Line, stmt.Token.Column)
			return nil
		case "stdoutWrite":
			c.emitAt(OpDeferPrint, stmt.Token.Line, stmt.Token.Column, c.addConstant(runtime.String{Value: call.Callee.String() + " expects a string argument"}))
			return nil
		}
	}
	if native.IsPureBuiltinModule(canonical) && !native.IsKnownBuiltinMember(canonical, name) {
		return c.compileUnknownBuiltinDefer(stmt, call)
	}
	if !isBytecodeCallableModule(canonical) {
		// Local static (Class.method) or any other module-qualified call the native path can't record: defer via a thunk.
		return c.compileDeferThunk(stmt, call)
	}
	if _, hasSpread := callSpreadIndex(call.Arguments); hasSpread {
		meta, err := c.compileSpreadCallArguments(call.Arguments)
		if err != nil {
			return err
		}
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: canonical + "." + name})
		operands := append([]int64{nameIndex, int64(len(call.Arguments))}, meta...)
		c.emitAt(OpDeferNativeCallSpread, stmt.Token.Line, stmt.Token.Column, operands...)
		return nil
	}
	hasNamedArgs := false
	for _, arg := range call.Arguments {
		if arg.Name != nil {
			hasNamedArgs = true
		}
		if err := c.compileExpression(arg.Value); err != nil {
			return err
		}
	}
	nameIndex := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: canonical + "." + name})
	if !hasNamedArgs {
		if err := validateNativeArity(canonical, name, call.Arguments); err != nil {
			return err
		}
		c.emitAt(OpDeferNativeCall, stmt.Token.Line, stmt.Token.Column, nameIndex, int64(len(call.Arguments)))
		return nil
	}
	if err := validateNativeNamedArgs(canonical, name, call.Arguments); err != nil {
		return err
	}
	operands := []int64{nameIndex, int64(len(call.Arguments))}
	for _, arg := range call.Arguments {
		operands = append(operands, c.argNameIndex(arg))
	}
	c.emitAt(OpDeferNativeCallNamed, stmt.Token.Line, stmt.Token.Column, operands...)
	return nil
}

// namesLocalClass reports whether name refers to a class declared in this chunk rather than a variable or function.
func (c *Compiler) namesLocalClass(name string) bool {
	if _, isVar := c.resolveName(name); isVar {
		return false
	}
	if len(c.funcs[strings.ToLower(name)]) > 0 {
		return false
	}
	classIndex, found := c.classes[strings.ToLower(name)]
	return found && int(classIndex) < len(c.chunk.Classes) && c.chunk.Classes[classIndex].Name == name
}

// compileDeferThunk defers a module-qualified / nested-selector / local-static call by freezing the callee value and its arguments at registration time (a closure thunk would instead capture them by execution-time reference).
// compileUnknownBuiltinDefer evaluates the arguments now and raises the unknown-function error at scope exit, as the evaluator does.
func (c *Compiler) compileUnknownBuiltinDefer(stmt *ast.SimpleStatement, call *ast.CallExpression) error {
	line, col := stmt.Token.Line, stmt.Token.Column
	for _, arg := range call.Arguments {
		if err := c.compileExpression(arg.Value); err != nil {
			return err
		}
		c.emitAt(OpPop, line, col)
	}
	raise := &ast.CallExpression{Token: call.Token, Callee: call.Callee}
	thunk := &ast.FunctionLiteral{Token: call.Token, Body: &ast.BlockStatement{Token: call.Token, Statements: []ast.Statement{&ast.ExpressionStatement{Token: call.Token, Expression: raise}}}, Inline: true}
	if err := c.compileExpression(thunk); err != nil {
		return err
	}
	c.emitAt(OpDeferCallableCall, line, col, 0)
	return nil
}

func (c *Compiler) compileDeferThunk(stmt *ast.SimpleStatement, call *ast.CallExpression) error {
	if err := c.compileExpression(call.Callee); err != nil {
		return err
	}
	if _, hasSpread := callSpreadIndex(call.Arguments); hasSpread {
		meta, err := c.compileSpreadCallArguments(call.Arguments)
		if err != nil {
			return err
		}
		operands := append([]int64{int64(len(call.Arguments))}, meta...)
		c.emitAt(OpDeferCallableCallSpread, stmt.Token.Line, stmt.Token.Column, operands...)
		return nil
	}
	hasNamedArgs := false
	for _, arg := range call.Arguments {
		if arg.Name != nil {
			hasNamedArgs = true
		}
		if err := c.compileExpression(arg.Value); err != nil {
			return err
		}
	}
	if !hasNamedArgs {
		c.emitAt(OpDeferCallableCall, stmt.Token.Line, stmt.Token.Column, int64(len(call.Arguments)))
		return nil
	}
	operands := []int64{int64(len(call.Arguments))}
	for _, arg := range call.Arguments {
		operands = append(operands, c.argNameIndex(arg))
	}
	c.emitAt(OpDeferCallableCallNamed, stmt.Token.Line, stmt.Token.Column, operands...)
	return nil
}

// compileDeferIdentifierSpread handles `defer someFunc(...xs)`: a compile-time-resolved function uses OpDeferFuncCallSpread; a variable holding a callable falls back to OpDeferCallableCallSpread, matching the non-spread branch's precedence.
func (c *Compiler) compileDeferIdentifierSpread(stmt *ast.SimpleStatement, call *ast.CallExpression, ident *ast.Identifier) error {
	if _, isVar := c.resolveName(ident.Value); !isVar {
		if indices := c.funcs[strings.ToLower(ident.Value)]; len(indices) > 1 {
			c.emitAt(OpMakeOverloaded, stmt.Token.Line, stmt.Token.Column, indices...)
			meta, err := c.compileSpreadCallArguments(call.Arguments)
			if err != nil {
				return err
			}
			operands := append([]int64{int64(len(call.Arguments))}, meta...)
			c.emitAt(OpDeferCallableCallSpread, stmt.Token.Line, stmt.Token.Column, operands...)
			return nil
		}
	}
	funcIdx, err := c.selectFunctionCallSpread(ident.Value)
	if err == nil {
		meta, compileErr := c.compileSpreadCallArguments(call.Arguments)
		if compileErr != nil {
			return compileErr
		}
		operands := append([]int64{funcIdx, int64(len(call.Arguments))}, meta...)
		c.emitAt(OpDeferFuncCallSpread, stmt.Token.Line, stmt.Token.Column, operands...)
		return nil
	}
	if resolved, isVar := c.resolveName(ident.Value); isVar {
		if resolved.kind == "local" {
			c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, resolved.slot)
		} else {
			c.emitAt(OpGetGlobal, stmt.Token.Line, stmt.Token.Column, resolved.slot)
		}
		meta, compileErr := c.compileSpreadCallArguments(call.Arguments)
		if compileErr != nil {
			return compileErr
		}
		operands := append([]int64{int64(len(call.Arguments))}, meta...)
		c.emitAt(OpDeferCallableCallSpread, stmt.Token.Line, stmt.Token.Column, operands...)
		return nil
	}
	return fmt.Errorf("defer: %w", err)
}

// argNameIndex returns the constant-pool index of a String holding the
// argument's keyword name, or -1 when the argument is positional. Used
// by the OpDefer*CallNamed encoders.
func (c *Compiler) argNameIndex(arg ast.CallArgument) int64 {
	if arg.Name == nil {
		return -1
	}
	idx := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: arg.Name.Value})
	return idx
}

func (c *Compiler) pushFinalizer(ctx finalizerContext) {
	if ctx.body != nil {
		ctx.scopes = append([]map[string]binding(nil), c.scopes...)
		ctx.loops = append([]*loopContext(nil), c.loops...)
	}
	c.finalizers = append(c.finalizers, ctx)
}

func (c *Compiler) popFinalizer() {
	c.finalizers = c.finalizers[:len(c.finalizers)-1]
}

func (c *Compiler) compileActiveFinalizers(line int, column int, depth int, includeIteratorFinalizers bool) error {
	finalizers := c.finalizers
	scopes, loops := c.scopes, c.loops
	defer func() { c.finalizers, c.scopes, c.loops = finalizers, scopes, loops }()
	for i := len(finalizers) - 1; i >= depth; i-- {
		ctx := finalizers[i]
		// A finalizer cannot re-enter itself through return, break or continue.
		c.finalizers = finalizers[:i:i]
		if ctx.hasIterSlot && includeIteratorFinalizers {
			c.emitAt(OpIterClose, line, column, ctx.iterSlot)
		}
		if ctx.popHandler {
			c.emitAt(OpPopExceptionHandler, line, column)
		}
		if ctx.hasWithCleanup {
			c.emitAt(OpGetLocal, line, column, ctx.withSlot)
			c.emitAt(OpWithExit, line, column)
		}
		if ctx.body != nil {
			c.scopes, c.loops = ctx.scopes, ctx.loops
			if err := c.compileBlock(ctx.body); err != nil {
				return err
			}
			c.scopes, c.loops = scopes, loops
		}
	}
	return nil
}

func (c *Compiler) compileIfStatement(stmt *ast.IfStatement) error {
	jumpIfFalse, err := c.compileConditionAndJumpIfFalse(stmt.Condition, stmt.Token.Line, stmt.Token.Column)
	if err != nil {
		return err
	}
	if err := c.compileBlock(stmt.Consequence); err != nil {
		return err
	}
	endJumps := []int{c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column)}
	c.patchJump(jumpIfFalse)
	for _, elseif := range stmt.ElseIfs {
		branchJump, err := c.compileConditionAndJumpIfFalse(elseif.Condition, stmt.Token.Line, stmt.Token.Column)
		if err != nil {
			return err
		}
		if err := c.compileBlock(elseif.Body); err != nil {
			return err
		}
		endJumps = append(endJumps, c.emitJump(OpJump, stmt.Token.Line, stmt.Token.Column))
		c.patchJump(branchJump)
	}
	if stmt.Alternative != nil {
		if err := c.compileBlock(stmt.Alternative); err != nil {
			return err
		}
	}
	for _, jump := range endJumps {
		c.patchJump(jump)
	}
	return nil
}

func (c *Compiler) compileSelectStatement(stmt *ast.SelectStatement) error {
	c.pushScope()
	defer c.popScope()
	line, col := stmt.Token.Line, stmt.Token.Column
	for _, sc := range stmt.Cases {
		if err := c.compileExpression(sc.Channel); err != nil {
			return err
		}
		hIdx := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "_h"})
		c.emitAt(OpGetField, sc.Token.Line, sc.Token.Column, hIdx)
		if sc.Kind == "send" {
			if err := c.compileExpression(sc.Value); err != nil {
				return err
			}
		}
	}
	hasDefault := int64(0)
	if stmt.Default != nil {
		hasDefault = 1
	}
	operands := []int64{int64(len(stmt.Cases)), hasDefault}
	bodyOffsetPositions := make([]int, 0, len(stmt.Cases)+1)
	bindingSlots := make([]int64, 0, len(stmt.Cases))
	for _, sc := range stmt.Cases {
		kindCode := int64(0)
		if sc.Kind == "send" {
			kindCode = 1
		}
		operands = append(operands, kindCode)
		// Placeholder for body offset; patched after body emitted.
		bodyOffsetPositions = append(bodyOffsetPositions, len(operands))
		operands = append(operands, -1)
		bindingSlot := int64(-1)
		if sc.Kind == "recv" && sc.Binding != "" {
			bindingSlot = c.allocateLocal()
		}
		bindingSlots = append(bindingSlots, bindingSlot)
		operands = append(operands, bindingSlot)
	}
	if hasDefault == 1 {
		bodyOffsetPositions = append(bodyOffsetPositions, len(operands))
		operands = append(operands, -1)
	}
	c.emitAt(OpSelect, line, col, operands...)
	selectIPos := len(c.chunk.Instructions) - 1
	endJumps := []int{}
	for i, sc := range stmt.Cases {
		c.chunk.Instructions[selectIPos].Operands[bodyOffsetPositions[i]] = int64(len(c.chunk.Instructions))
		c.pushScope()
		if sc.Kind == "recv" && sc.Binding != "" {
			c.scopes[len(c.scopes)-1][sc.Binding] = binding{kind: "local", slot: bindingSlots[i]}
		}
		if sc.Body != nil {
			if err := c.compileBlock(sc.Body); err != nil {
				c.popScope()
				return err
			}
		}
		c.popScope()
		endJumps = append(endJumps, c.emitJump(OpJump, sc.Token.Line, sc.Token.Column))
	}
	if hasDefault == 1 {
		c.chunk.Instructions[selectIPos].Operands[bodyOffsetPositions[len(stmt.Cases)]] = int64(len(c.chunk.Instructions))
		if err := c.compileBlock(stmt.Default); err != nil {
			return err
		}
		endJumps = append(endJumps, c.emitJump(OpJump, line, col))
	}
	for _, j := range endJumps {
		c.patchJump(j)
	}
	return nil
}

func (c *Compiler) compileMatchStatement(stmt *ast.MatchStatement) error {
	c.pushScope()
	defer c.popScope()
	if err := c.compileExpression(stmt.Expr); err != nil {
		return err
	}
	valueSlot := c.allocateLocal()
	c.emitAt(OpDefineLocal, stmt.Token.Line, stmt.Token.Column, valueSlot)
	endJumps := []int{}
	for _, matchCase := range stmt.Cases {
		c.pushScope()
		nextJumps, err := c.compileMatchCaseCondition(valueSlot, matchCase)
		if err != nil {
			c.popScope()
			return err
		}
		if matchCase.Body != nil {
			if err := c.compileBlock(matchCase.Body); err != nil {
				c.popScope()
				return err
			}
		} else if matchCase.Value != nil {
			// Arrow-bodied arm in statement position: run the action,
			// discard the value.
			if err := c.compileExpression(matchCase.Value); err != nil {
				c.popScope()
				return err
			}
			c.discardValue(matchCase.Value, matchCase.Token.Line, matchCase.Token.Column)
		}
		c.popScope()
		endJumps = append(endJumps, c.emitJump(OpJump, matchCase.Token.Line, matchCase.Token.Column))
		for _, nextJump := range nextJumps {
			c.patchJump(nextJump)
		}
	}
	hint := matchExhaustivenessHint(stmt.Cases)
	hintIndex := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: hint})
	c.emitAt(OpGetLocal, stmt.Token.Line, stmt.Token.Column, valueSlot)
	c.emitAt(OpMatchError, stmt.Token.Line, stmt.Token.Column, hintIndex)
	for _, jump := range endJumps {
		c.patchJump(jump)
	}
	return nil
}

func (c *Compiler) compileBlock(block *ast.BlockStatement) error {
	c.pushScope()
	defer c.popScope()
	if c.blockScoped() && len(block.FunctionNames()) > 0 {
		depth := len(c.scopes) - 1
		defer delete(c.forwardFuncs, depth)
		if err := c.declareForwardFunctions(block, depth); err != nil {
			return err
		}
	}
	for _, stmt := range block.Statements {
		if err := c.compileStatement(stmt); err != nil {
			return c.withStatementLocation(stmt, err)
		}
	}
	return nil
}

// blockScoped reports whether a function declared here is local to its block rather than a module-level function.
func (c *Compiler) blockScoped() bool {
	return c.inFunc > 0 || len(c.scopes) > 1
}

// declareForwardFunctions reserves a slot per nested function so sibling and closure bodies can call it before its declaration.
func (c *Compiler) declareForwardFunctions(block *ast.BlockStatement, depth int) error {
	slots := map[string]int64{}
	for i, stmt := range block.Statements {
		fn, ok := stmt.(*ast.FunctionStatement)
		if !ok || fn.Static || fn.Name == nil {
			continue
		}
		name := fn.Name.Value
		if _, seen := slots[name]; seen {
			continue
		}
		earlier := &freeVarSet{defined: map[string]bool{}, free: map[string]bool{}, sameFrame: true}
		for _, prior := range block.Statements[:i] {
			earlier.scanStatement(prior)
		}
		if earlier.defined[name] {
			continue
		}
		if earlier.free[name] {
			line, column := firstIdentifierUse(block.Statements[:i], name, fn.Token)
			return locatedError{line: line, column: column, err: fmt.Errorf("%q is used before its declaration", name)}
		}
		slot := c.allocateLocal()
		slots[name] = slot
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: name})
		c.emitAt(OpDeclareFunction, fn.Token.Line, fn.Token.Column, slot, nameIndex)
	}
	if c.forwardFuncs == nil {
		c.forwardFuncs = map[int]map[string]int64{}
	}
	c.forwardFuncs[depth] = slots
	return nil
}

func firstIdentifierUse(stmts []ast.Statement, name string, fallback token.Token) (int, int) {
	found := fallback
	done := false
	for _, stmt := range stmts {
		ast.Inspect(stmt, func(node any) {
			if ident, ok := node.(*ast.Identifier); ok && !done && ident.Value == name {
				found, done = ident.Token, true
			}
		})
		if done {
			break
		}
	}
	return found.Line, found.Column
}

func (c *Compiler) compileMatchExpression(expr *ast.MatchExpression) error {
	mark := c.takeBranchMark()
	expected := c.currentExpectedType()
	c.pushScope()
	defer c.popScope()
	if err := c.compileExpression(expr.Expr); err != nil {
		return err
	}
	valueSlot := c.allocateLocal()
	c.emitAt(OpDefineLocal, expr.Token.Line, expr.Token.Column, valueSlot)
	endJumps := []int{}
	for _, matchCase := range expr.Cases {
		c.pushScope()
		nextJumps, err := c.compileMatchCaseCondition(valueSlot, matchCase)
		if err != nil {
			c.popScope()
			return err
		}
		if matchCase.Value == nil {
			c.emitConstant(runtime.Null{}, matchCase.Token.Line, matchCase.Token.Column)
		} else {
			c.literalMark = mark
			if err := c.compileExpressionWithExpected(matchCase.Value, expected); err != nil {
				c.popScope()
				return err
			}
		}
		c.popScope()
		endJumps = append(endJumps, c.emitJump(OpJump, matchCase.Token.Line, matchCase.Token.Column))
		for _, nextJump := range nextJumps {
			c.patchJump(nextJump)
		}
	}
	hint := matchExhaustivenessHint(expr.Cases)
	hintIndex := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: hint})
	c.emitAt(OpGetLocal, expr.Token.Line, expr.Token.Column, valueSlot)
	c.emitAt(OpMatchError, expr.Token.Line, expr.Token.Column, hintIndex)
	for _, jump := range endJumps {
		c.patchJump(jump)
	}
	return nil
}

func matchExhaustivenessHint(cases []ast.MatchCase) string {
	for _, mc := range cases {
		if mc.Default && mc.Guard == nil {
			return "no match case matched"
		}
	}
	return "no match case matched (add a 'default:' case to handle all values)"
}

func (c *Compiler) compileMatchCaseCondition(valueSlot int64, matchCase ast.MatchCase) ([]int, error) {
	if matchCase.Default {
		if matchCase.Guard == nil {
			return nil, nil
		}
		jp, err := c.compileConditionAndJumpIfFalse(matchCase.Guard, matchCase.Token.Line, matchCase.Token.Column)
		if err != nil {
			return nil, err
		}
		return []int{jp}, nil
	}
	line, col := matchCase.Token.Line, matchCase.Token.Column
	c.emitAt(OpGetLocal, line, col, valueSlot)
	switch {
	case matchCase.EnumVariant != nil:
		ev := matchCase.EnumVariant
		typeName := ev.Enum.Value + "." + ev.Variant.Value
		c.emitConstant(runtime.String{Value: typeName}, line, col)
		c.emitAt(OpInstanceOf, line, col)
	case matchCase.Type != nil:
		if leaves, ok := ast.CaseNameLeaves(matchCase.Type); ok && matchCase.Name == nil && c.caseNamesNeedValue(leaves) {
			if err := c.emitCaseNameLeaves(valueSlot, leaves, line, col); err != nil {
				return nil, err
			}
			break
		}
		c.emitInstanceofTarget(matchCase.Type.String(), matchCase.Type, line, col)
	case matchCase.ListPattern != nil:
		c.emitAt(OpMatchListShape, line, col, int64(len(matchCase.ListPattern.Bindings)))
	case matchCase.Pattern != nil:
		if err := c.compileExpression(matchCase.Pattern); err != nil {
			return nil, err
		}
		c.emitAt(OpEqual, line, col)
	default:
		return nil, fmt.Errorf("match case has no pattern")
	}
	var nextJumps []int
	bodyJumps := []int{}
	if len(matchCase.Alternates) > 0 {
		primaryFail := c.emitJump(OpJumpIfFalse, line, col)
		bodyJumps = append(bodyJumps, c.emitJump(OpJump, line, col))
		c.patchJump(primaryFail)
		for i, alt := range matchCase.Alternates {
			c.emitAt(OpGetLocal, line, col, valueSlot)
			if err := c.emitOrAlternateCheck(alt, line, col); err != nil {
				return nil, err
			}
			if i == len(matchCase.Alternates)-1 {
				nextJumps = append(nextJumps, c.emitJump(OpJumpIfFalse, line, col))
			} else {
				altFail := c.emitJump(OpJumpIfFalse, line, col)
				bodyJumps = append(bodyJumps, c.emitJump(OpJump, line, col))
				c.patchJump(altFail)
			}
		}
		for _, jp := range bodyJumps {
			c.patchJump(jp)
		}
	} else {
		nextJumps = []int{c.emitJump(OpJumpIfFalse, line, col)}
	}
	if matchCase.EnumVariant != nil {
		for i, param := range matchCase.EnumVariant.Params {
			if param.Name != nil {
				c.emitAt(OpGetLocal, line, col, valueSlot)
				idxName := strconv.Itoa(i)
				nameIndex := int64(len(c.chunk.Constants))
				c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: idxName})
				c.emitAt(OpGetField, line, col, nameIndex)
				c.emitAt(OpDefineLocal, line, col, c.defineLocal(param.Name.Value))
			}
		}
	}
	if matchCase.ListPattern != nil {
		for i, binding := range matchCase.ListPattern.Bindings {
			if binding.Literal != nil {
				c.emitAt(OpGetLocal, line, col, valueSlot)
				c.emitConstant(runtime.SmallInt{Value: int64(i)}, line, col)
				c.emitAt(OpIndex, line, col)
				if err := c.compileExpression(binding.Literal); err != nil {
					return nil, err
				}
				c.emitAt(OpEqual, line, col)
				nextJumps = append(nextJumps, c.emitJump(OpJumpIfFalse, line, col))
				continue
			}
			isWildcard := binding.Name == nil || binding.Name.Value == "_"
			if binding.Type == nil && isWildcard {
				continue
			}
			c.emitAt(OpGetLocal, line, col, valueSlot)
			c.emitConstant(runtime.SmallInt{Value: int64(i)}, line, col)
			c.emitAt(OpIndex, line, col)
			if binding.Type != nil {
				c.emitInstanceofTarget(binding.Type.String(), binding.Type, line, col)
				nextJumps = append(nextJumps, c.emitJump(OpJumpIfFalse, line, col))
				if !isWildcard {
					c.emitAt(OpGetLocal, line, col, valueSlot)
					c.emitConstant(runtime.SmallInt{Value: int64(i)}, line, col)
					c.emitAt(OpIndex, line, col)
				}
			}
			if isWildcard {
				continue
			}
			c.emitAt(OpDefineLocal, line, col, c.defineLocal(binding.Name.Value))
		}
	}
	if matchCase.Name != nil {
		c.emitAt(OpGetLocal, matchCase.Token.Line, matchCase.Token.Column, valueSlot)
		c.emitAt(OpDefineLocal, matchCase.Token.Line, matchCase.Token.Column, c.defineLocal(matchCase.Name.Value))
	}
	if matchCase.Guard != nil {
		jp, err := c.compileConditionAndJumpIfFalse(matchCase.Guard, matchCase.Token.Line, matchCase.Token.Column)
		if err != nil {
			return nil, err
		}
		nextJumps = append(nextJumps, jp)
	}
	return nextJumps, nil
}

// emitOrAlternateCheck replaces the subject on the stack with whether one or-pattern alternate matches it.
func (c *Compiler) emitOrAlternateCheck(alt ast.Expression, line, col int) error {
	if ident, ok := alt.(*ast.Identifier); ok {
		if isOrAlternateBuiltinType(ident.Value) {
			c.emitConstant(runtime.String{Value: ident.Value}, line, col)
			c.emitAt(OpInstanceOf, line, col)
			return nil
		}
		return c.emitCaseNameTest(&ast.TypeRef{Token: ident.Token, Name: ident.Value}, line, col)
	}
	if err := c.compileExpression(alt); err != nil {
		return err
	}
	c.emitAt(OpEqual, line, col)
	return nil
}

func (c *Compiler) caseNamesNeedValue(leaves []*ast.TypeRef) bool {
	for _, leaf := range leaves {
		if c.caseNameNeedsValue(leaf) {
			return true
		}
	}
	return false
}

// caseNameNeedsValue reports whether a bare case name may denote a value, which only its runtime value can settle.
func (c *Compiler) caseNameNeedsValue(leaf *ast.TypeRef) bool {
	if c.resolveTypeRef(leaf).String() != leaf.String() {
		if _, bound := c.resolveName(leaf.Name); !bound {
			return false
		}
	}
	name := leaf.Name
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		_, bound := c.resolveName(name)
		return bound
	}
	return !c.isLocalEnumName(name[:dot])
}

func (c *Compiler) isLocalEnumName(name string) bool {
	if resolved, ok := c.resolveName(name); ok && resolved.kind == "local" {
		return false
	}
	index, ok := c.enums[strings.ToLower(name)]
	if !ok || int(index) >= len(c.chunk.Constants) {
		return false
	}
	def, ok := c.chunk.Constants[index].(*runtime.EnumDef)
	return ok && def.Name == name
}

func (c *Compiler) caseNameHeadKnown(head string) bool {
	if _, ok := c.resolveName(head); ok {
		return true
	}
	if _, ok := c.moduleAliases[head]; ok {
		return true
	}
	if _, ok := c.fromImports[head]; ok {
		return true
	}
	lower := strings.ToLower(head)
	_, isClass := c.classes[lower]
	_, isEnum := c.enums[lower]
	_, isInterface := c.interfaces[lower]
	return isClass || isEnum || isInterface || runtime.IsBuiltinErrorClass(head)
}

func (c *Compiler) fromImportedMember(name string) (string, bool) {
	resolved, bound := c.resolveName(name)
	if bound && resolved.kind == "local" {
		return "", false
	}
	qualified, ok := c.scopedFromImports[resolved.slot]
	if !bound || !ok {
		qualified, ok = c.fromImports[name]
		if ok && bound && resolved.slot != c.globals[name] {
			ok = false
		}
	}
	if !ok || !strings.Contains(qualified, ".") {
		return "", false
	}
	return qualified, true
}

func (c *Compiler) isModulePrefix(prefix string) bool {
	if _, imported := c.moduleAliases[prefix]; !imported {
		return false
	}
	head, _, _ := strings.Cut(prefix, ".")
	resolved, bound := c.resolveName(head)
	if c.sourceModuleAliases[prefix] {
		return !bound || resolved.kind != "local"
	}
	return !bound
}

// emitCaseNameLeaves pushes whether the subject matches any leaf; the subject is already on the stack.
func (c *Compiler) emitCaseNameLeaves(valueSlot int64, leaves []*ast.TypeRef, line, col int) error {
	var matchedJumps []int
	for i, leaf := range leaves {
		if i > 0 {
			c.emitAt(OpGetLocal, line, col, valueSlot)
		}
		if err := c.emitCaseNameTest(leaf, line, col); err != nil {
			return err
		}
		if i == len(leaves)-1 {
			break
		}
		next := c.emitJump(OpJumpIfFalse, line, col)
		c.emitConstant(runtime.Bool{Value: true}, line, col)
		matchedJumps = append(matchedJumps, c.emitJump(OpJump, line, col))
		c.patchJump(next)
	}
	for _, jump := range matchedJumps {
		c.patchJump(jump)
	}
	return nil
}

// emitCaseNameTest replaces the subject on the stack with whether it matches a bare case name.
func (c *Compiler) emitCaseNameTest(leaf *ast.TypeRef, line, col int) error {
	name := leaf.Name
	if !c.caseNameNeedsValue(leaf) {
		c.emitInstanceofTarget(name, leaf, line, col)
		return nil
	}
	var doneJumps []int
	typeTest := func() {
		c.emitAt(OpPop, line, col)
		c.emitInstanceofTarget(name, leaf, line, col)
		doneJumps = append(doneJumps, c.emitJump(OpJump, line, col))
	}
	dot := strings.LastIndexByte(name, '.')
	imported, isFromImport := c.fromImportedMember(name)
	switch {
	case isFromImport:
		member := strings.LastIndexByte(imported, '.')
		c.emitAt(OpMatchModuleMember, line, col, c.addConstant(runtime.String{Value: imported[:member]}), c.addConstant(runtime.String{Value: imported[member+1:]}))
	case dot >= 0 && c.isModulePrefix(name[:dot]):
		c.emitAt(OpMatchModuleMember, line, col, c.addConstant(runtime.String{Value: c.canonicalModule(name[:dot])}), c.addConstant(runtime.String{Value: name[dot+1:]}))
	default:
		if dot >= 0 {
			if head, _, _ := strings.Cut(name, "."); !c.caseNameHeadKnown(head) {
				return fmt.Errorf("line %d:%d: unknown type or value %q in case pattern", leaf.Token.Line, leaf.Token.Column, head)
			}
			if err := c.compileExpression(ast.NameExpression(leaf.Token, name[:dot])); err != nil {
				return err
			}
			c.emitAt(OpMatchTypeKind, line, col, 0)
			notEnum := c.emitJump(OpJumpIfFalse, line, col)
			typeTest()
			c.patchJump(notEnum)
			c.emitAt(OpPop, line, col)
		}
		if err := c.compileExpression(ast.NameExpression(leaf.Token, name)); err != nil {
			return err
		}
		c.emitAt(OpMatchTypeKind, line, col, 1)
	}
	notType := c.emitJump(OpJumpIfFalse, line, col)
	typeTest()
	c.patchJump(notType)
	c.emitAt(OpEqual, line, col)
	for _, jump := range doneJumps {
		c.patchJump(jump)
	}
	return nil
}

func isOrAlternateBuiltinType(name string) bool {
	switch name {
	case "string", "int", "float", "decimal", "bool", "bytes", "list", "dict", "set", "range", "null":
		return true
	}
	return false
}

func (c *Compiler) patchLoopContinues(loop *loopContext, target int) {
	for _, jump := range loop.continueJumps {
		c.chunk.Instructions[jump].Operands[0] = int64(target)
	}
}

// discardValue drops the value of expr, just compiled, removing a print call's null rather than popping it.
func (c *Compiler) discardValue(expr ast.Expression, line, column int) {
	if call, ok := expr.(*ast.CallExpression); ok && call == c.displayResultCall && c.displayResultAt == len(c.chunk.Instructions)-1 {
		c.chunk.Instructions = c.chunk.Instructions[:c.displayResultAt]
		c.displayResultAt, c.displayResultCall = -1, nil
		return
	}
	if c.discardStoreResult(expr) {
		return
	}
	c.emitAt(OpPop, line, column)
}

// discardStoreResult turns the store ending an assignment or increment statement into its non-pushing form.
func (c *Compiler) discardStoreResult(expr ast.Expression) bool {
	switch e := expr.(type) {
	case *ast.AssignmentExpression, *ast.PostfixExpression:
	case *ast.PrefixExpression:
		if !ast.IsIncrementOperator(e.Operator) {
			return false
		}
		n := len(c.chunk.Instructions)
		if n >= 3 && intSlotUpdateOps[c.chunk.Instructions[n-3].Op] && c.chunk.Instructions[n-2].Op == OpPop &&
			(c.chunk.Instructions[n-1].Op == OpGetLocal || c.chunk.Instructions[n-1].Op == OpGetGlobal) &&
			c.chunk.Instructions[n-1].Operands[0] == c.chunk.Instructions[n-3].Operands[0] {
			c.chunk.Instructions = c.chunk.Instructions[:n-2]
			c.markDiscarded()
			return true
		}
	default:
		return false
	}
	n := len(c.chunk.Instructions)
	if n == 0 || !discardableStoreOps[c.chunk.Instructions[n-1].Op] || c.chunk.Instructions[n-1].Discard {
		return false
	}
	c.markDiscarded()
	return true
}

func (c *Compiler) markDiscarded() {
	c.chunk.Instructions[len(c.chunk.Instructions)-1].Discard = true
}

var intSlotUpdateOps = map[Op]bool{OpIncLocalInt: true, OpDecLocalInt: true, OpIncGlobalInt: true, OpDecGlobalInt: true}

// discardableStoreOps push the value they store; their handlers skip the push when Discard is set.
var discardableStoreOps = map[Op]bool{
	OpSetLocal: true, OpSetGlobal: true, OpAppendLocalList: true, OpAppendGlobalList: true,
	OpIncLocalInt: true, OpDecLocalInt: true, OpIncGlobalInt: true, OpDecGlobalInt: true,
	OpAddLocalIntLocal: true, OpSubLocalIntLocal: true, OpAddLocalIntConst: true, OpSubLocalIntConst: true,
	OpAddLocalIntGlobal: true, OpSubLocalIntGlobal: true, OpAddGlobalIntGlobal: true, OpSubGlobalIntGlobal: true,
	OpAddGlobalIntConst: true, OpSubGlobalIntConst: true, OpAddGlobalIntLocal: true, OpSubGlobalIntLocal: true,
}
