package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// prepareCallbacks must run before a built-in calls the program from a goroutine of its own; handlerArg is -1 for a shared handler.
func (vm *VM) prepareCallbacks(module, function string, args []runtime.Value, handlerArg int) {
	entry, isEntry := native.IsolatedEntryFor(module, function)
	if !isEntry && !native.CallsBackShared(module, function) {
		return
	}
	runtime.GuardCaptures()
	if handlerArg < 0 || entry.OptionsArg >= 0 && len(args) > entry.OptionsArg && hasErrorCallback(args[entry.OptionsArg]) {
		vm.shareModuleVars()
	}
}

// hasErrorCallback matters as onError runs against program state even when requests are isolated.
func hasErrorCallback(options runtime.Value) bool {
	dict, ok := options.(runtime.Dict)
	if !ok {
		return false
	}
	_, found := dict.GetStringEntry("onError")
	return found
}
