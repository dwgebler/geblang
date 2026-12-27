package bytecode

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// typeFit is what compilation can tell about a value of one static type used as another.
type typeFit int

const (
	fitNo typeFit = iota
	// fitMaybe depends on ancestry in another module, so the analyzer and the runtime check decide.
	fitMaybe
	fitYes
)

type declaredSupertypes struct {
	name    string
	parents []string
}

// isBuiltinType reports a built-in type keyword; in any other letter case the word names a user type.
func isBuiltinType(name string) bool {
	return ast.IsBuiltinTypeName(name) && name == strings.ToLower(name)
}

// namesOutsideType reports a built-in or from-imported type, whatever this file declares under the same letters.
func (c *Compiler) namesOutsideType(name string) bool {
	return c.importsType(name) || isBuiltinType(name)
}

// importsType leaves out a native type name recorded as standing for itself.
func (c *Compiler) importsType(name string) bool {
	qualified, recorded := c.importedTypeName(name)
	return recorded && qualified != name
}

func (c *Compiler) declaredHere(name string) (declaredSupertypes, bool) {
	declared, ok := c.supertypes[strings.ToLower(name)]
	return declared, ok && !c.namesOutsideType(name)
}

// recordSupertypes notes the written supertypes of every local class, interface and enum, which a call may need before the declaration is compiled.
func (c *Compiler) recordSupertypes(program *ast.Program) {
	c.supertypes = map[string]declaredSupertypes{}
	for _, stmt := range program.Statements {
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
		}
		var name string
		var refs []*ast.TypeRef
		switch stmt := stmt.(type) {
		case *ast.ClassStatement:
			name, refs = stmt.Name.Value, append(refs, stmt.Implements...)
			if stmt.Extends != nil {
				refs = append(refs, stmt.Extends)
			}
		case *ast.InterfaceStatement:
			name, refs = stmt.Name.Value, stmt.Parents
		case *ast.EnumStatement:
			name, refs = stmt.Name.Value, stmt.Implements
		default:
			continue
		}
		parents := make([]string, len(refs))
		for i, ref := range refs {
			parents[i] = c.nominalTypeRef(ref).Name
		}
		c.supertypes[strings.ToLower(name)] = declaredSupertypes{name: name, parents: parents}
	}
}

func (c *Compiler) staticClassFit(target, actual string) typeFit {
	declared, local := c.declaredFit(target, actual, map[string]bool{}), c.staticClassAssignable(target, actual)
	switch {
	case local:
		return max(declared, fitMaybe)
	case c.localFitsOnly:
		return fitNo
	}
	return declared
}

// declaredFit follows the declared supertypes of actual to target, ending with fitMaybe where they leave this file.
func (c *Compiler) declaredFit(target, actual string, seen map[string]bool) typeFit {
	if runtime.TypeNamesMatch(target, actual) || runtime.TypeNamesMatch(c.qualifiedTypeName(target), c.qualifiedTypeName(actual)) {
		return fitYes
	}
	if declared, local := c.declaredHere(actual); local {
		key := strings.ToLower(actual)
		if seen[key] {
			return fitNo
		}
		seen[key] = true
		best := fitNo
		for _, parent := range declared.parents {
			best = max(best, c.declaredFit(target, parent, seen))
		}
		return best
	}
	if c.namesBuiltinError(actual) {
		if !c.namesBuiltinError(target) {
			return fitNo
		}
		for name := actual; name != ""; name = runtime.BuiltinErrorParent(name) {
			if name == target {
				return fitYes
			}
		}
		return fitNo
	}
	module, class, foreign := c.foreignType(actual)
	if !foreign || isNativeClassName(module, class) {
		return fitNo
	}
	targetModule, targetClass, targetForeign := c.foreignType(target)
	if _, local := c.declaredHere(target); local || isBuiltinType(target) && !targetForeign {
		return fitNo
	}
	if c.classRelations != nil && (targetForeign || c.namesBuiltinError(target)) {
		// Ancestry read from another module only refuses; it never drops a runtime check.
		if assignable, known := c.classRelations(targetModule, targetClass, module, class); known && !assignable {
			return fitNo
		}
	}
	return fitMaybe
}

// argumentsDecideOverload reports a call whose overload depends on the runtime arguments: compilation found a tie, or another overload may fit too.
func (c *Compiler) argumentsDecideOverload(indices []int64, picked int64, err error, args []ast.CallArgument, paramOffset int, filterReturn bool) bool {
	if err != nil {
		return isAmbiguousOverload(err)
	}
	if len(indices) < 2 {
		return false
	}
	proven := c.argumentsProven(c.chunk.Functions[picked], args, paramOffset)
	if proven {
		// The pick takes the arguments unwidened, so only an overload doing the same can tie with it.
		defer func(saved bool) { c.strictNumerics = saved }(c.strictNumerics)
		c.strictNumerics = true
	}
	for _, index := range indices {
		function := c.chunk.Functions[index]
		if index == picked || filterReturn && !c.returnMayFitExpected(function) {
			continue
		}
		if proven && !slices.Contains(preferDerived([]int64{picked, index}, c.overloadDepth), index) {
			continue
		}
		ordered, err := c.orderFunctionArguments(function, args, paramOffset)
		if err != nil {
			continue
		}
		ordered = slices.Clone(ordered)
		for i, arg := range ordered {
			if arg != nil && c.hidesDeclaredType(c.expressionStaticType(arg)) {
				ordered[i] = nil
			}
		}
		if c.staticArgumentsMayMatch(function, ordered, paramOffset) {
			return true
		}
	}
	return false
}

func (c *Compiler) returnMayFitExpected(function FunctionInfo) bool {
	expected := c.currentExpectedType()
	return expected == "" || c.staticFunctionReturnAssignable(function, expected) || !c.localFitsOnly && c.expectsUnion()
}

func (c *Compiler) expectsUnion() bool {
	_, union := vmSplitTopLevelUnion(c.expandStaticAliases(c.currentExpectedType()))
	return union
}

// methodArgumentsDecide is argumentsDecideOverload for a method call, whose runtime selection cannot leave out an overload by its return type.
func (c *Compiler) methodArgumentsDecide(indices []int64, picked int64, err error, args []ast.CallArgument, paramOffset int) bool {
	if err != nil {
		return isAmbiguousOverload(err)
	}
	expected := c.currentExpectedType()
	for _, index := range indices {
		if expected != "" && !c.staticFunctionReturnAssignable(c.chunk.Functions[index], expected) {
			return positionalArguments(args) == nil && c.returnDecidesNamed(indices, picked, args, paramOffset)
		}
	}
	return c.argumentsDecideOverload(indices, picked, nil, args, paramOffset, true)
}

// returnDecidesNamed reports a named call where only the expected type rules out another overload that may take the arguments.
func (c *Compiler) returnDecidesNamed(indices []int64, picked int64, args []ast.CallArgument, paramOffset int) bool {
	pick, _, err := c.selectFunctionIndicesCallIgnoringReturn("", indices, args, paramOffset)
	return err != nil || pick != picked || c.argumentsDecideOverload(indices, picked, nil, args, paramOffset, false)
}

// hidesDeclaredType reports a type parameter in scope that shares its name with a declared, imported or built-in class.
func (c *Compiler) hidesDeclaredType(typ string) bool {
	if !c.namesTypeParameter(typ) {
		return false
	}
	name := strings.TrimPrefix(typ, "?")
	_, declared := c.supertypes[strings.ToLower(name)]
	return declared || c.namesOutsideType(name) || runtime.IsBuiltinErrorClass(name)
}

// argumentsProven reports that function accepts args whatever their runtime values are.
func (c *Compiler) argumentsProven(function FunctionInfo, args []ast.CallArgument, paramOffset int) bool {
	ordered, err := c.orderFunctionArguments(function, args, paramOffset)
	if err != nil {
		return false
	}
	params := functionTypeParameterSetOrNil(function)
	for i, arg := range ordered {
		index := min(i+paramOffset, len(function.ParamTypes)-1)
		if arg == nil || index < 0 {
			continue
		}
		target := function.ParamTypes[index]
		if target == "" || target == "any" || params[strings.ToLower(target)] {
			continue
		}
		actual := c.provenStaticType(arg)
		if actual == "" || c.namesTypeParameter(actual) || mentionsTypeName(target, params) {
			return false
		}
		if target != actual && (strings.Contains(target, "<") || !c.staticTypeProven(target, actual)) {
			return false
		}
	}
	return true
}

// sharedArgumentHints types each argument where every overload that takes it agrees on its parameter type.
func (c *Compiler) sharedArgumentHints(indices []int64, args []ast.CallArgument, paramOffset int) []string {
	functions := make([]FunctionInfo, len(indices))
	for i, index := range indices {
		functions[i] = c.chunk.Functions[index]
	}
	return argumentHintsOf(functions, args, paramOffset)
}

// parentArgumentHints is sharedArgumentHints for a parent call by the class being compiled; an empty method means its constructor.
func (c *Compiler) parentArgumentHints(method string, args []ast.CallArgument) []string {
	parentIndex := c.chunk.Classes[c.classStack[len(c.classStack)-1]].ParentIndex
	if parentIndex < 0 || int(parentIndex) >= len(c.chunk.Classes) {
		return nil
	}
	parent := c.chunk.Classes[parentIndex]
	indices := parent.ConstructorIndices
	if method != "" {
		if _, foreignAncestor := c.crossModuleBoundary(parent); foreignAncestor {
			return nil
		}
		indices, _ = c.lookupMethod(parent, method)
	}
	functions := make([]FunctionInfo, len(indices))
	for i, index := range indices {
		functions[i] = c.parentBoundFunction(index)
	}
	return argumentHintsOf(functions, args, 1)
}

func argumentHintsOf(functions []FunctionInfo, args []ast.CallArgument, paramOffset int) []string {
	hints := make([]string, len(args))
	firstSpread, spread := callSpreadIndex(args)
	for n, function := range functions {
		for i, arg := range args {
			position := i + paramOffset
			if arg.Name != nil {
				position = slices.IndexFunc(function.ParamNames, func(name string) bool { return strings.EqualFold(name, arg.Name.Value) })
			} else if spread && i >= firstSpread {
				position = -1
			}
			hint := ""
			if position >= 0 {
				hint = argumentTypeHint(function, position)
			}
			if n == 0 {
				hints[i] = hint
			} else if hints[i] != hint {
				hints[i] = ""
			}
		}
	}
	return hints
}

func (c *Compiler) foreignType(name string) (module, class string, ok bool) {
	name = c.qualifiedTypeName(name)
	dot := strings.LastIndex(name, ".")
	if dot <= 0 {
		return "", name, false
	}
	return name[:dot], name[dot+1:], true
}

func (c *Compiler) qualifiedTypeName(name string) string {
	if qualified, imported := c.importedTypeName(name); imported {
		return qualified
	}
	return c.staticCanonicalTypeName(name)
}

func isNativeClassName(module, class string) bool {
	if kind, isHandle := native.HandleKindNamed(class); isHandle && kind.Module == module {
		return true
	}
	return native.IsNativeType(module, class)
}
