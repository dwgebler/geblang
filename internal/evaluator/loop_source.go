package evaluator

import (
	"slices"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// loopSource is what the calls in a loop's source opened for that loop alone.
type loopSource struct {
	e      *Evaluator
	opened runtime.Value
}

// evalLoopSource evaluates a loop's source, and returns what it opened when nothing else can hold that.
func (e *Evaluator) evalLoopSource(source ast.Expression, env *runtime.Environment) (runtime.Value, *loopSource, error) {
	call, ok := source.(*ast.CallExpression)
	if !ok {
		value, err := e.evalExpression(source, env)
		return value, nil, err
	}
	imported := func(call *ast.CallExpression) string { return importedOpener(call, env) }
	openings := ast.LoopOpenings(source, imported)
	if len(openings) == 0 {
		value, err := e.evalExpression(source, env)
		return value, nil, err
	}
	opened := &loopSource{e: e}
	value, err := e.evalLoopOpening(call, env, openings, opened)
	if opened.opened == nil {
		return value, nil, err
	}
	if err != nil {
		opened.release(!fatalSignal(signal{}, err))
	}
	return value, opened, err
}

// importedOpener names the stdlib opener or reader that a call's callee was imported as, or "" when it is neither or its module is a source module.
func importedOpener(call *ast.CallExpression, env *runtime.Environment) string {
	qualified := ""
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
		qualified = env.ImportSource(callee.Value)
	case *ast.SelectorExpression:
		ident, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil {
			return ""
		}
		value, _ := env.Get(ident.Value)
		if module, ok := value.(*runtime.Module); ok && module.Env == nil {
			qualified = module.Canonical + "." + callee.Name.Value
		}
	}
	if qualified == ast.LoopReader || runtime.IsLoopOpener(qualified) {
		return qualified
	}
	return ""
}

// evalLoopOpening evaluates call after the call it is made on or reads from, noting what the openings among them opened.
func (e *Evaluator) evalLoopOpening(call *ast.CallExpression, env *runtime.Environment, openings []ast.LoopOpening, opened *loopSource) (runtime.Value, error) {
	made := *call
	var receiver runtime.Value
	if selector, ok := call.Callee.(*ast.SelectorExpression); ok && !selector.Parenthesized {
		if ident, named := selector.Object.(*ast.Identifier); named {
			receiver, _ = env.Get(ident.Value)
		} else {
			var err error
			if inner, isCall := selector.Object.(*ast.CallExpression); isCall {
				receiver, err = e.evalLoopOpening(inner, env, openings, opened)
			} else {
				receiver, err = e.evalExpression(selector.Object, env)
			}
			if err != nil {
				return nil, err
			}
			on := *selector
			on.Object = &ast.PrecomputedValue{Token: selector.Token, Value: receiver, Source: selector.Object.String()}
			made.Callee = &on
		}
	}
	if importedOpener(call, env) == ast.LoopReader && len(call.Arguments) > 0 {
		if inner, ok := call.Arguments[0].Value.(*ast.CallExpression); ok && !call.Arguments[0].Spread {
			handle, err := e.evalLoopOpening(inner, env, openings, opened)
			if err != nil {
				return nil, err
			}
			made.Arguments = slices.Clone(call.Arguments)
			made.Arguments[0].Value = &ast.PrecomputedValue{Token: inner.Token, Value: handle, Source: inner.String()}
		}
	}
	value, err := e.evalExpression(&made, env)
	if err != nil || opened.opened != nil {
		return value, err
	}
	for _, opening := range openings {
		if opening.Call != call {
			continue
		}
		if opening.Qualified != "" && runtime.OpensForLoop(opening.Qualified, e.program.Bundled) ||
			opening.Qualified == "" && runtime.ReceiverOpensForLoop(receiver, call.Callee.(*ast.SelectorExpression).Name.Value, e.program.Bundled) {
			opened.opened = value
		}
	}
	return value, nil
}

// during runs the loop over iterable and then releases the source, before the loop when its values are already read.
func (s *loopSource) during(iterable runtime.Value, loop func() (signal, error)) (sig signal, err error) {
	if _, read := iterable.(*runtime.List); read {
		s.release(true)
		return loop()
	}
	ended := false
	defer func() {
		if !ended {
			s.release(false)
		}
	}()
	sig, err = loop()
	ended = true
	s.release(!fatalSignal(sig, err))
	return sig, err
}

// release closes what was opened; an error has nowhere to go once the loop is over. runsCode is false after a FatalError or in an abandoned generator, when no program code may run.
func (s *loopSource) release(runsCode bool) {
	if subscription := runtime.OpenedSubscription(s.opened); subscription != nil {
		if runsCode {
			s.e.endSubscription(subscription)
		}
		return
	}
	for _, handle := range runtime.OpenedHandles(s.opened) {
		if native.CloseModule(handle.Kind) == native.SocketHandle.Module {
			_, _ = s.e.netClose(nil, []runtime.Value{handle})
		} else {
			_, _ = s.e.ioClose(nil, []runtime.Value{handle})
		}
	}
}
