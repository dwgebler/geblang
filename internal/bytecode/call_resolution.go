package bytecode

import (
	"slices"
	"strings"

	"geblang/internal/ast"
)

// methodCallSite is an OpMethodCall whose receiver is statically a class of this chunk.
type methodCallSite struct {
	classIndex int64
	method     string
	argc       int
	literals   []int
}

// staticCallSite is an OpCallStaticMethod whose arguments were compiled against function.
type staticCallSite struct {
	classIndex int64
	method     string
	argc       int
	function   int64
	named      bool
}

// importAliasReceiver reports a receiver naming a source-module import alias that no local shadows.
func (c *Compiler) importAliasReceiver(selector *ast.SelectorExpression) bool {
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok || selector.Optional || !c.sourceModuleAliases[ident.Value] {
		return false
	}
	resolved, ok := c.resolveName(ident.Value)
	return ok && resolved.kind == "global"
}

// importedMemberReceiver reports a call receiver `alias.Member` on a source-module import alias, compiled as the alias load plus one OpGetField.
func (c *Compiler) importedMemberReceiver(selector *ast.SelectorExpression, receiverStart, argsStart int) bool {
	inner, ok := selector.Object.(*ast.SelectorExpression)
	if !ok || selector.Optional || !c.importAliasReceiver(inner) {
		return false
	}
	return argsStart-receiverStart == 2 && c.chunk.Instructions[argsStart-1].Op == OpGetField
}

// recordMethodCallSite notes a call the end of compilation may turn into OpCallGuardedMethod.
func (c *Compiler) recordMethodCallSite(selector *ast.SelectorExpression, expr *ast.CallExpression, nameIndex int64) bool {
	if len(expr.TypeArguments) > 0 {
		return false
	}
	typeName := c.staticReceiverType(selector.Object)
	if typeName == "" {
		return false
	}
	classIndex, ok := c.classes[strings.ToLower(typeName)]
	if !ok || !strings.EqualFold(c.chunk.Classes[classIndex].Name, typeName) {
		return false
	}
	var literals []int
	for i, arg := range expr.Arguments {
		if arg.Name != nil || arg.Spread {
			return false
		}
		if ast.HasIntegerLiteralResult(arg.Value) {
			literals = append(literals, i)
		}
	}
	if c.methodSites == nil {
		c.methodSites = map[int64]methodCallSite{}
	}
	c.methodSites[nameIndex] = methodCallSite{classIndex: classIndex, method: strings.ToLower(selector.Name.Value), argc: len(expr.Arguments), literals: literals}
	return true
}

func (c *Compiler) recordStaticCallSite(classIndex, nameIndex int64, method string, argc int, function int64, named bool) {
	if c.staticSites == nil {
		c.staticSites = map[int64]staticCallSite{}
	}
	c.staticSites[nameIndex] = staticCallSite{classIndex: classIndex, method: strings.ToLower(method), argc: argc, function: function, named: named}
}

// resolveCallSites runs once every class table is final, since a method or subclass declared after a call site still changes its dispatch.
func (c *Compiler) resolveCallSites() {
	if len(c.methodSites) == 0 && len(c.staticSites) == 0 {
		return
	}
	names := make(map[string]int, len(c.chunk.Classes))
	for _, classInfo := range c.chunk.Classes {
		names[strings.ToLower(classInfo.Name)]++
	}
	for i := range c.chunk.Instructions {
		instruction := &c.chunk.Instructions[i]
		switch instruction.Op {
		case OpMethodCall:
			site, ok := c.methodSites[instruction.Operands[0]]
			if !ok || int(instruction.Operands[1]) != site.argc {
				continue
			}
			fnIndex, ok := c.guardedMethodTarget(site, names)
			if !ok {
				continue
			}
			if c.methodNeverOverridden(site) {
				instruction.Op = OpCallResolvedMethod
				instruction.Operands = []int64{fnIndex, instruction.Operands[1]}
			} else {
				instruction.Op = OpCallGuardedMethod
				instruction.Operands = []int64{instruction.Operands[0], instruction.Operands[1], site.classIndex, fnIndex}
			}
		case OpCallStaticMethod:
			site, ok := c.staticSites[instruction.Operands[1]]
			if !ok || instruction.Operands[0] != site.classIndex || int(instruction.Operands[2]) != site.argc {
				continue
			}
			if c.staticCallResolvable(site, names) {
				instruction.Op = OpCallResolvedStatic
				instruction.Operands = []int64{instruction.Operands[0], instruction.Operands[1], instruction.Operands[2], site.function}
			}
		}
	}
}

// plainClassChain reports a chain of uniquely named, undecorated, non-generic classes ending inside this chunk.
func (c *Compiler) plainClassChain(classIndex int64, names map[string]int) bool {
	for index := classIndex; ; {
		if index < 0 || int(index) >= len(c.chunk.Classes) {
			return false
		}
		classInfo := &c.chunk.Classes[index]
		if names[strings.ToLower(classInfo.Name)] != 1 || len(classInfo.TypeParameters) > 0 || len(classInfo.ParentArguments) > 0 || len(classInfo.Decorators) > 0 {
			return false
		}
		for _, args := range classInfo.ImplementsArguments {
			if len(args) > 0 {
				return false
			}
		}
		if classInfo.ParentIndex < 0 {
			return classInfo.ParentName == ""
		}
		index = classInfo.ParentIndex
	}
}

// plainCallTarget reports a function entered with exactly its declared parameters and no wrapping.
func (c *Compiler) plainCallTarget(fnIndex int64, params int) bool {
	if fnIndex < 0 || int(fnIndex) >= len(c.chunk.Functions) {
		return false
	}
	fn := &c.chunk.Functions[fnIndex]
	return !fn.Async && !fn.IsGenerator && !fn.Variadic && len(fn.Decorators) == 0 && len(fn.TypeParameters) == 0 && len(fn.OuterTypeParameters) == 0 && len(fn.ParamSlots) == params
}

func (c *Compiler) guardedMethodTarget(site methodCallSite, names map[string]int) (int64, bool) {
	if !c.plainClassChain(site.classIndex, names) {
		return 0, false
	}
	indices, ok := c.lookupMethod(c.chunk.Classes[site.classIndex], site.method)
	if !ok || len(indices) != 1 || !c.plainCallTarget(indices[0], site.argc+1) {
		return 0, false
	}
	fnIndex := indices[0]
	owner := c.declaringChainClass(site.classIndex, fnIndex, false)
	if owner < 0 || len(c.chunk.Classes[owner].MethodDecorators[site.method]) > 0 {
		return 0, false
	}
	// An int literal bound to a float or decimal parameter is converted by runtime overload selection.
	fn := &c.chunk.Functions[fnIndex]
	if len(site.literals) > 0 && len(fn.ParamTypes) != site.argc+1 {
		return 0, false
	}
	for _, position := range site.literals {
		if !c.intLiteralKeepsType(fn.ParamTypes[position+1]) {
			return 0, false
		}
	}
	return fnIndex, true
}

// methodNeverOverridden reports that every receiver typed as the site's class runs the same method, so the call needs no class guard.
func (c *Compiler) methodNeverOverridden(site methodCallSite) bool {
	return !c.exportedClasses[strings.ToLower(c.chunk.Classes[site.classIndex].Name)] && !c.classHasSubclassOverriding(site.classIndex, site.method)
}

func (c *Compiler) staticCallResolvable(site staticCallSite, names map[string]int) bool {
	if !c.plainClassChain(site.classIndex, names) {
		return false
	}
	indices, ok := c.lookupStaticMethod(c.chunk.Classes[site.classIndex], site.method)
	if !ok || !slices.Contains(indices, site.function) || (len(indices) != 1 && !site.named) || !c.plainCallTarget(site.function, site.argc) {
		return false
	}
	owner := c.declaringChainClass(site.classIndex, site.function, true)
	return owner >= 0 && len(c.chunk.Classes[owner].StaticDecorators[site.method]) == 0
}

func (c *Compiler) declaringChainClass(classIndex, fnIndex int64, static bool) int64 {
	for index := classIndex; index >= 0 && int(index) < len(c.chunk.Classes); index = c.chunk.Classes[index].ParentIndex {
		table := c.chunk.Classes[index].Methods
		if static {
			table = c.chunk.Classes[index].StaticMethods
		}
		for _, set := range table {
			for _, candidate := range set {
				if candidate == fnIndex {
					return index
				}
			}
		}
	}
	return -1
}

func (c *Compiler) intLiteralKeepsType(paramType string) bool {
	name := strings.ToLower(strings.TrimPrefix(paramType, "?"))
	switch name {
	case "", "int", "any", "string", "bool":
		return true
	}
	_, isClass := c.classes[name]
	_, isInterface := c.interfaces[name]
	_, isEnum := c.enums[name]
	return isClass || isInterface || isEnum
}
