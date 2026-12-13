package desugar

import (
	"fmt"

	"geblang/internal/ast"
	"geblang/internal/semantic"
)

// callbackShape says which arrow parameters a list<T> method's callback receives.
type callbackShape int

const (
	elementArg     callbackShape = iota // fn(T)
	elementPair                         // fn(T, T)
	elementAndPeer                      // fn(T, U), U from the other list argument
	accumulator                         // fn(A, T), A from the other argument
)

var listCallbacks = map[string]callbackShape{
	"map": elementArg, "filter": elementArg, "find": elementArg, "findLast": elementArg,
	"any": elementArg, "all": elementArg, "count": elementArg, "partition": elementArg,
	"groupBy": elementArg, "indexBy": elementArg, "sortBy": elementArg, "maxBy": elementArg,
	"minBy": elementArg, "sumBy": elementArg, "averageBy": elementArg, "topBy": elementArg,
	"binarySearchBy": elementArg, "differenceBy": elementArg, "intersectionBy": elementArg,
	"containsBy": elementArg, "flatMap": elementArg, "uniqueBy": elementArg,
	"takeWhile": elementArg, "dropWhile": elementArg,
	"sort": elementPair, "sorted": elementPair,
	"zipWith": elementAndPeer,
	"reduce":  accumulator, "scan": accumulator,
}

// Arrows gives untyped arrow parameters the element types of the list method they are passed to, and rejects any it cannot type.
func Arrows(program *ast.Program) error {
	return ArrowsWith(program, nil)
}

// ArrowsWith is Arrows with variables already bound outside program, such as earlier REPL lines.
func ArrowsWith(program *ast.Program, bound map[string]*ast.TypeRef) error {
	if len(inferredParams(program)) == 0 {
		return nil
	}
	// Each round can type a receiver that depends on an arrow typed in the previous one.
	for round := 0; round < 8; round++ {
		types, hints := semantic.ResolveArrowContext(program, bound)
		hinted := applyArrowHints(hints)
		if !inferArrowTypes(program, types) && !hinted {
			break
		}
	}
	for _, param := range inferredParams(program) {
		tok := param.Name.Token
		return &PositionError{Line: tok.Line, Column: tok.Column,
			Message: fmt.Sprintf("arrow parameter %s needs a type here; write (Type %s) => ...", param.Name.Value, param.Name.Value)}
	}
	return nil
}

// PositionError is a desugaring error tied to a source position.
type PositionError struct {
	Line, Column int
	Message      string
}

func (e *PositionError) Error() string {
	return fmt.Sprintf("%d:%d: %s", e.Line, e.Column, e.Message)
}

// InferredDeclTypes is the static type of each top-level `let` written without a type, where the checker can see it.
func InferredDeclTypes(program *ast.Program, bound map[string]*ast.TypeRef) map[string]*ast.TypeRef {
	types := semantic.ResolveExpressionTypesWith(program, bound)
	out := map[string]*ast.TypeRef{}
	for _, stmt := range program.Statements {
		decl, ok := stmt.(*ast.DeclarationStatement)
		if !ok || decl.Type != nil || decl.Name == nil || decl.Value == nil {
			continue
		}
		if t := types[decl.Value]; !t.CallResult {
			if ref := typeRefFor(t); ref != nil {
				out[decl.Name.Value] = ref
			}
		}
	}
	return out
}

func inferArrowTypes(program *ast.Program, types map[ast.Expression]semantic.ExprType) bool {
	changed := false
	ast.Inspect(program, func(node any) {
		call, ok := node.(*ast.CallExpression)
		if !ok {
			return
		}
		sel, ok := call.Callee.(*ast.SelectorExpression)
		if !ok || sel.Name == nil || sel.Optional {
			return
		}
		shape, ok := listCallbacks[sel.Name.Value]
		if !ok {
			return
		}
		recv := types[sel.Object]
		if !recv.Known || recv.Nullable || recv.Name != "list" || len(recv.Args) != 1 {
			return
		}
		elem := typeRefFor(recv.Args[0])
		for i, arg := range call.Arguments {
			fn, ok := arg.Value.(*ast.FunctionLiteral)
			if !ok || !fn.Arrow || arg.Spread {
				continue
			}
			var want []*ast.TypeRef
			switch shape {
			case elementArg:
				want = []*ast.TypeRef{elem}
			case elementPair:
				want = []*ast.TypeRef{elem, elem}
			case elementAndPeer:
				peer := otherArgType(call, i, types)
				if peer.Known && peer.Name == "list" && len(peer.Args) == 1 {
					want = []*ast.TypeRef{elem, typeRefFor(peer.Args[0])}
				} else {
					want = []*ast.TypeRef{elem, nil}
				}
			case accumulator:
				want = []*ast.TypeRef{typeRefFor(otherArgType(call, i, types)), elem}
			}
			for j := range fn.Parameters {
				if j < len(want) && want[j] != nil && fn.Parameters[j].Type.Inferred {
					fn.Parameters[j].Type = want[j]
					changed = true
				}
			}
		}
	})
	return changed
}

func applyArrowHints(hints map[*ast.FunctionLiteral][]*ast.TypeRef) bool {
	changed := false
	for fn, params := range hints {
		for j, hint := range params {
			if hint != nil && j < len(fn.Parameters) && fn.Parameters[j].Type.Inferred {
				fn.Parameters[j].Type = hint.Clone()
				changed = true
			}
		}
	}
	return changed
}

func otherArgType(call *ast.CallExpression, skip int, types map[ast.Expression]semantic.ExprType) semantic.ExprType {
	for i, arg := range call.Arguments {
		if i != skip && !arg.Spread {
			return types[arg.Value]
		}
	}
	return semantic.ExprType{}
}

// typeRefFor converts a statically known type; unknown or any yields nil so the parameter stays untyped.
func typeRefFor(t semantic.ExprType) *ast.TypeRef {
	if t.Name == "any" {
		return nil
	}
	return typeArgRef(t)
}

// typeArgRef is typeRefFor where a nested any is a real type argument, as in dict<string, any>.
func typeArgRef(t semantic.ExprType) *ast.TypeRef {
	if t.Operator != "" && len(t.Members) > 1 {
		ref := typeArgRef(t.Members[0])
		for _, member := range t.Members[1:] {
			right := typeArgRef(member)
			if ref == nil || right == nil {
				return nil
			}
			ref = &ast.TypeRef{Left: ref, Operator: t.Operator, Right: right}
		}
		return ref
	}
	if !t.Known || t.Name == "" || t.Name == "null" {
		return nil
	}
	ref := &ast.TypeRef{Name: t.Name, Nullable: t.Nullable}
	for _, arg := range t.Args {
		inner := typeArgRef(arg)
		if inner == nil {
			return nil
		}
		ref.Arguments = append(ref.Arguments, inner)
	}
	return ref
}

func inferredParams(program *ast.Program) []*ast.Parameter {
	var out []*ast.Parameter
	ast.Inspect(program, func(node any) {
		fn, ok := node.(*ast.FunctionLiteral)
		if !ok || !fn.Arrow {
			return
		}
		for i := range fn.Parameters {
			if fn.Parameters[i].Type != nil && fn.Parameters[i].Type.Inferred {
				out = append(out, &fn.Parameters[i])
			}
		}
	})
	return out
}
