package bytecode

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// provenCallSite is an OpCall whose argument mask holds while none of names is written after its declaration.
type provenCallSite struct {
	operands []int64
	names    []string
}

// provenArgMask marks each argument of a direct call that provably satisfies its parameter type; the VM skips those checks.
func (c *Compiler) provenArgMask(function FunctionInfo, args []ast.Expression) (int64, []string) {
	for _, decorators := range function.ParamDecorators {
		if len(decorators) > 0 {
			return 0, nil
		}
	}
	if function.Variadic || len(function.Decorators) > 0 || function.Async || function.IsGenerator || len(function.TypeParameters) > 0 || len(function.OuterTypeParameters) > 0 || len(function.DefaultTypeParams) > 0 || len(args) != len(function.ParamTypes) || len(args) > 62 {
		return 0, nil
	}
	var mask int64
	var names []string
	for i, arg := range args {
		if arg == nil {
			continue
		}
		target := function.ParamTypes[i]
		if !c.provableParamType(target) {
			continue
		}
		actual, name := c.strictArgType(arg)
		if actual == "" || !c.strictAssignable(target, actual) {
			continue
		}
		mask |= 1 << uint(i)
		if name != "" {
			names = append(names, name)
		}
	}
	return mask, names
}

func (c *Compiler) provableParamType(name string) bool {
	if name == "" || strings.ContainsAny(name, "?<>[]|&.() ") {
		return false
	}
	lower := strings.ToLower(name)
	if _, alias := c.typeAliases[lower]; alias {
		return false
	}
	if c.typeAliasLookup != nil && typealias.ExpandString(name, c.typeAliasLookup) != name {
		return false
	}
	if c.inScopeTypeParams()[lower] {
		return false
	}
	switch name {
	case "string", "int", "bool", "decimal", "float":
		return true
	}
	_, ok := c.strictLocalClass(name)
	return ok
}

func (c *Compiler) strictLocalClass(name string) (ClassInfo, bool) {
	lower := strings.ToLower(name)
	if _, imported := c.fromImports[name]; imported {
		return ClassInfo{}, false
	}
	if _, isEnum := c.enums[lower]; isEnum {
		return ClassInfo{}, false
	}
	if _, isIface := c.interfaces[lower]; isIface {
		return ClassInfo{}, false
	}
	index, ok := c.classes[lower]
	if !ok || index < 0 || int(index) >= len(c.chunk.Classes) {
		return ClassInfo{}, false
	}
	info := c.chunk.Classes[index]
	if info.Name != name || len(info.TypeParameters) > 0 {
		return ClassInfo{}, false
	}
	return info, true
}

func (c *Compiler) strictAssignable(target, actual string) bool {
	if target == actual {
		return true
	}
	info, ok := c.strictLocalClass(actual)
	if !ok {
		return false
	}
	for seen := 0; seen < len(c.chunk.Classes); seen++ {
		if info.ParentIndex < 0 || int(info.ParentIndex) >= len(c.chunk.Classes) {
			return false
		}
		info = c.chunk.Classes[info.ParentIndex]
		if info.Name == target {
			return true
		}
	}
	return false
}

// strictArgType is the static type of a literal, a constructor call, or a checked typed binding (whose name it also returns).
func (c *Compiler) strictArgType(expr ast.Expression) (string, string) {
	switch e := expr.(type) {
	case *ast.StringLiteral, *ast.InterpolatedString:
		return "string", ""
	case *ast.IntegerLiteral:
		return "int", ""
	case *ast.DecimalLiteral:
		return "decimal", ""
	case *ast.FloatLiteral:
		return "float", ""
	case *ast.Literal:
		if _, ok := e.Value.(bool); ok {
			return "bool", ""
		}
	case *ast.CallExpression:
		if name := c.strictConstructorClass(e); name != "" {
			return name, ""
		}
	case *ast.Identifier:
		resolved, ok := c.resolveName(e.Value)
		if ok && resolved.checked && !resolved.deleted && resolved.declared != nil && c.provableParamType(resolved.typ) {
			return resolved.typ, e.Value
		}
	}
	return "", ""
}

func (c *Compiler) strictConstructorClass(call *ast.CallExpression) string {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || len(call.TypeArguments) > 0 {
		return ""
	}
	if _, shadowed := c.resolveName(ident.Value); shadowed {
		return ""
	}
	if _, ok := c.strictLocalClass(ident.Value); !ok {
		return ""
	}
	return ident.Value
}

// checkedDeclaration reports whether a typed declaration's value is proven or runtime-asserted to match its type.
func (c *Compiler) checkedDeclaration(declType string, declRef *ast.TypeRef, value ast.Expression) bool {
	if declRef == nil || value == nil || declRef.Nullable || !c.provableParamType(declType) {
		return false
	}
	if !c.provenAssignable(declRef, value) {
		return true
	}
	actual, name := c.strictArgType(value)
	return actual != "" && name == "" && c.strictAssignable(declType, actual)
}

// clearUnprovenCallMasks drops a call's mask when any binding it relied on is reassigned anywhere in the chunk's source.
func (c *Compiler) clearUnprovenCallMasks(program *ast.Program) {
	needed := false
	for _, site := range c.provenSites {
		needed = needed || len(site.names) > 0
	}
	if !needed {
		return
	}
	written := map[string]bool{}
	visit := func(node any) {
		visitWrites(node, func(name string, _ ast.Expression, _ bool) { written[name] = true })
	}
	ast.Inspect(program, visit)
	for fn := range c.injectedDefaults {
		ast.Inspect(fn, visit)
	}
	for _, site := range c.provenSites {
		for _, name := range site.names {
			if written[name] {
				site.operands[2] = 0
				break
			}
		}
	}
}

func (c *Compiler) markParamChecked(param ast.Parameter) {
	if param.Type == nil || param.Variadic || param.Default != nil || param.Type.Nullable || !c.provableParamType(c.bytecodeTypeName(param.Type)) {
		return
	}
	c.markLocalChecked(param.Name.Value)
}
