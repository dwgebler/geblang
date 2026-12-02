package semantic

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

func (a *Analyzer) checkPrimitiveCallbackArguments(call *ast.CallExpression, recv typeInfo, selector *ast.SelectorExpression) {
	doc, ok := native.CatalogPrimitiveMethods[recv.name][selector.Name.Value]
	if !ok {
		return
	}
	for _, arg := range call.Arguments {
		if arg.Spread || arg.Hole {
			return
		}
	}
	names := make([]string, len(call.Arguments))
	for i, arg := range call.Arguments {
		if arg.Name != nil {
			names[i] = arg.Name.Value
		}
	}
	sources, bound, err := native.BindPrimitiveCall(recv.name, selector.Name.Value, native.ArgNames(names, len(names)))
	if !bound || err != nil {
		return
	}
	ordered := *call
	ordered.Arguments = make([]ast.CallArgument, len(sources))
	for i, source := range sources {
		if !source.IsDefault() {
			ordered.Arguments[i] = ast.CallArgument{Value: call.Arguments[source.Index].Value}
		}
	}
	label := recv.name + "." + selector.Name.Value
	first := ""
	for _, raw := range append([][]string{doc.Params}, doc.Alternates...) {
		params := parseNativeParams(raw)
		mismatch, mapped := a.nativeArgMismatch(label, params, call.Arguments)
		if !mapped {
			continue
		}
		if mismatch == "" {
			for position, arg := range ordered.Arguments {
				if arg.Value == nil || position >= len(params) {
					continue
				}
				param := params[position]
				if param.typ != "func" && param.typ != "callable" && selector.Name.Value != "search" {
					continue
				}
				if detail := a.primitiveCallbackMismatch(selector.Name.Value, arg.Value, recv, &ordered, params); detail != "" {
					mismatch = label + ": " + detail
					break
				}
			}
		}
		if mismatch == "" {
			return
		}
		if first == "" {
			first = mismatch
		}
	}
	if first != "" {
		a.errorAt(selector.Name.Token, "%s", first)
	}
}

func (a *Analyzer) primitiveCallbackMismatch(method string, value ast.Expression, recv typeInfo, call *ast.CallExpression, params []nativeParam) string {
	arity := 1
	switch method {
	case "reduce", "scan", "sort", "sorted", "zipWith":
		arity = 2
	}
	if recv.name == "dict" && (method == "filter" || method == "any" || method == "all") {
		arity = 2
	}
	var signatures []methodInfo
	switch fn := value.(type) {
	case *ast.Identifier:
		if bound, ok := a.lookup(fn.Value); ok {
			declaration := bound.functionDeclaration
			if declaration == nil || declaration.Name.Value != fn.Value {
				return ""
			}
			if global, ok := a.scopes[0][fn.Value]; !ok || global.functionDeclaration != declaration {
				signatures = []methodInfo{a.methodInfoFromFunction(declaration)}
				break
			}
		}
		signatures = a.functions[strings.ToLower(fn.Value)]
	case *ast.FunctionLiteral:
		for _, parameter := range fn.Parameters {
			if parameter.Variadic {
				return ""
			}
		}
		info := methodInfo{minArgs: len(fn.Parameters), returnType: a.typeInfoFromRef(fn.ReturnType)}
		for i, p := range fn.Parameters {
			info.parameters = append(info.parameters, a.typeInfoFromRef(p.Type))
			if p.Default != nil && i < info.minArgs {
				info.minArgs = i
			}
		}
		signatures = []methodInfo{info}
	}
	if len(signatures) == 0 {
		return ""
	}
	for _, sig := range signatures {
		minimum := sig.minArgs
		if sig.variadic && minimum == len(sig.parameters) {
			minimum--
		}
		if arity < minimum || !sig.variadic && arity > len(sig.parameters) {
			continue
		}
		inputs := make([]typeInfo, arity)
		if len(recv.args) > 0 {
			for i := range inputs {
				inputs[i] = recv.args[0]
			}
		}
		if recv.name == "string" {
			for i := range inputs {
				inputs[i] = typeInfo{name: "string", known: true}
			}
		}
		if recv.name == "dict" {
			if (method == "mapValues" || method == "search") && len(recv.args) > 1 {
				inputs[0] = recv.args[1]
			}
			if arity == 2 && len(recv.args) > 1 {
				inputs[1] = recv.args[1]
			}
		}
		argumentType := func(name string) typeInfo {
			for i, arg := range call.Arguments {
				if arg.Name != nil {
					if strings.EqualFold(arg.Name.Value, name) {
						return a.expressionTypeName(arg.Value)
					}
				} else if i < len(params) && params[i].name == name {
					return a.expressionTypeName(arg.Value)
				}
			}
			return typeInfo{}
		}
		if method == "reduce" || method == "scan" {
			inputs[0] = argumentType("initial")
		}
		if method == "zipWith" {
			other := argumentType("other")
			inputs[1] = typeInfo{}
			if len(other.args) > 0 {
				inputs[1] = other.args[0]
			}
		}
		compatible := true
		for i, input := range inputs {
			if i < len(sig.parameters) && input.known && input.name != "any" && sig.parameters[i].known && sig.parameters[i].name != "any" && !a.isAssignable(sig.parameters[i], input) {
				compatible = false
			}
		}
		if !compatible {
			continue
		}
		switch method {
		case "filter", "find", "findLast", "any", "all", "count", "partition", "takeWhile", "dropWhile", "indexBy", "search":
			if sig.returnType.known && sig.returnType.name != "any" && sig.returnType.name != "bool" {
				continue
			}
		case "sort", "sorted":
			if sig.returnType.known && sig.returnType.name != "any" && sig.returnType.name != "bool" && sig.returnType.name != "int" {
				continue
			}
		}
		return ""
	}
	return fmt.Sprintf("callback must accept %d argument(s) with compatible parameter and return types", arity)
}

func (a *Analyzer) explainInvariantArgument(call *ast.CallExpression, callee *ast.Identifier, args []typeInfo, signature methodInfo) bool {
	for i, actual := range args {
		if i >= len(signature.parameters) {
			break
		}
		expected := signature.parameters[i]
		class, ok := a.classes[expected.name]
		if !ok || len(class.typeParams) == 0 || expected.name != actual.name || len(expected.args) == 0 || a.isAssignable(expected, actual) {
			continue
		}
		tok := callee.Token
		if call.Arguments[i].Value != nil {
			if position := tokenOfExpression(call.Arguments[i].Value); position.Line > 0 {
				tok = position
			}
		}
		a.errorAt(tok, "%s expects %s for argument %d, got %s; generic class type arguments are invariant", callee.Value, expected.display(), i+1, actual.display())
		return true
	}
	return false
}
