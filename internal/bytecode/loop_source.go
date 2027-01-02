package bytecode

import (
	goruntime "runtime"
	"slices"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// importedCallee names the stdlib opener or reader that a call's callee was imported as, or "" when it is neither or its module is a run-time value.
func (c *Compiler) importedCallee(call *ast.CallExpression) string {
	switch callee := call.Callee.(type) {
	case *ast.Identifier:
		qualified, _ := c.fromImportedMember(callee.Value)
		return loopOpenerName(qualified)
	case *ast.SelectorExpression:
		module, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil || c.sourceModuleAliases[module.Value] || !c.isModulePrefix(module.Value) {
			return ""
		}
		return loopOpenerName(c.moduleAliases[module.Value] + "." + callee.Name.Value)
	}
	return ""
}

func loopOpenerName(qualified string) string {
	if qualified == ast.LoopReader || runtime.IsLoopOpener(qualified) {
		return qualified
	}
	return ""
}

// takeLoopOpening removes and returns the opening that call makes for the loop being compiled.
func (c *Compiler) takeLoopOpening(call *ast.CallExpression) (ast.LoopOpening, bool) {
	for i, opening := range c.loopOpenings {
		if opening.Call == call {
			c.loopOpenings = slices.Delete(slices.Clone(c.loopOpenings), i, i+1)
			return opening, true
		}
	}
	return ast.LoopOpening{}, false
}

// compileLoopOpening compiles the call and hands what it opened to the loop.
func (c *Compiler) compileLoopOpening(opening ast.LoopOpening) error {
	outerCall, outerOwner := c.cursorCall, c.cursorOwner
	c.cursorCall, c.cursorOwner = opening.Call, -1
	err := c.compileExpression(opening.Call)
	owner := c.cursorOwner
	c.cursorCall, c.cursorOwner = outerCall, outerOwner
	if err != nil {
		return err
	}
	name := opening.Qualified
	if name == "" {
		if owner < 0 {
			return nil
		}
		name = opening.Call.Callee.(*ast.SelectorExpression).Name.Value
	}
	token := opening.Call.Token
	c.emitAt(OpLoopSource, token.Line, token.Column, owner, c.addConstant(runtime.String{Value: name}), c.loopSourceSlot)
	if c.loopSourceSlot < 0 {
		c.loopSourceSlot = c.allocateLocal()
	}
	c.emitAt(OpDefineLocal, token.Line, token.Column, c.loopSourceSlot)
	return nil
}

// loopSource is what the calls in a loop's source opened for that loop alone.
type loopSource struct {
	opened  runtime.Value
	natives StatefulNativeCaller
}

func (s *loopSource) TypeName() string { return "loop source" }
func (s *loopSource) Inspect() string  { return "<loop source>" }

// ReleaseCursor closes the handles; an error has nowhere to go once the loop is over.
func (s *loopSource) ReleaseCursor() {
	if s.natives == nil {
		return
	}
	openedHandles{s.natives, runtime.OpenedHandles(s.opened)}.close()
}

type openedHandles struct {
	natives StatefulNativeCaller
	handles []runtime.NativeObject
}

func (o openedHandles) close() {
	for _, handle := range o.handles {
		_, _ = o.natives.CallBuiltin(native.CloseModule(handle.Kind), "close", []runtime.Value{handle}, nil)
	}
}

// openLoopSource registers what the call on the stack top opened, so that any way out of the loop's source or the loop closes it, and pushes it for the loop's own variable, or null.
func (vm *VM) openLoopSource(instruction Instruction) {
	vm.push(vm.loopSourceOf(instruction))
}

func (vm *VM) loopSourceOf(instruction Instruction) runtime.Value {
	if at := vm.waitingLoopSource(instruction.Operands[2]); at >= 0 {
		return vm.openGenerators[at].cursor.(*loopSource)
	}
	if len(vm.stack) == 0 || vm.moduleLoader == nil {
		return runtime.Null{}
	}
	name := vm.curMod.Chunk.Constants[instruction.Operands[1]].(runtime.String).Value
	if slot := instruction.Operands[0]; slot >= 0 {
		receiver, err := vm.getLocal(slot)
		if err != nil || !runtime.ReceiverOpensForLoop(receiver, name, vm.moduleLoader.ModuleBundled) {
			return runtime.Null{}
		}
	} else if !runtime.OpensForLoop(name, vm.moduleLoader.ModuleBundled) {
		return runtime.Null{}
	}
	source := &loopSource{opened: vm.stack[len(vm.stack)-1].ToValue(), natives: vm.statefulNative}
	if source.natives != nil && runtime.OpenedSubscription(source.opened) == nil {
		// A generator dropped while it waits inside the loop never leaves it.
		goruntime.AddCleanup(source, openedHandles.close, openedHandles{source.natives, runtime.OpenedHandles(source.opened)})
	}
	vm.openGenerators = append(vm.openGenerators, openGenerator{cursor: source, depth: len(vm.defers), handlers: len(vm.exceptionHandlers), frames: len(vm.frames)})
	return source
}

// waitingLoopSource is the index of the source in the loop's variable slot when it is open and its loop has not started, or -1.
func (vm *VM) waitingLoopSource(slot int64) int {
	if slot < 0 || len(vm.openGenerators) == 0 {
		return -1
	}
	value, err := vm.getLocal(slot)
	if err != nil {
		return -1
	}
	source, ok := value.(*loopSource)
	if !ok {
		return -1
	}
	return slices.IndexFunc(vm.openGenerators, func(open openGenerator) bool { return open.iter == nil && open.cursor == source })
}

// claimLoopSource ties the source in slot to the loop's iterator, or closes it when the loop walks values already read.
func (vm *VM) claimLoopSource(iter *iteratorValue, slot int64) bool {
	at := vm.waitingLoopSource(slot)
	if at < 0 {
		return false
	}
	if iter.generator == nil && iter.userIter == nil {
		cursor := vm.openGenerators[at].cursor
		vm.openGenerators = slices.Delete(vm.openGenerators, at, at+1)
		vm.releaseCursor(cursor)
		return true
	}
	vm.openGenerators[at].iter, vm.openGenerators[at].gen = iter, iter.generator
	iter.ownsCursor = true
	return true
}

// releaseCursor closes what a loop that has ended owned; unlike ReleaseCursor it may run program code.
func (vm *VM) releaseCursor(cursor runtime.LoopCursor) {
	if cursor == nil {
		return
	}
	if source, ok := cursor.(*loopSource); ok {
		if subscription := runtime.OpenedSubscription(source.opened); subscription != nil {
			_, _ = vm.CallMethod(subscription, "close", nil)
			return
		}
	}
	cursor.ReleaseCursor()
}
