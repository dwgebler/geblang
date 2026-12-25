package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// NativeCaller is the caller this VM makes its hosted native calls through.
func (vm *VM) NativeCaller() any { return vm.statefulNative }

// ConversionContext gives a hosted native this VM's hooks into program classes.
func (vm *VM) ConversionContext() native.ConversionContext { return vm.natives.ConversionContext() }

// DisplayString renders a value for a hosted native as println does.
func (vm *VM) DisplayString(value runtime.Value) (string, error) { return vm.displayString(value) }

// InvokeInstanceMethod runs a method of instance for a hosted native; handled is false when it has none of that name.
func (vm *VM) InvokeInstanceMethod(instance *runtime.Instance, name string, args []runtime.Value) (result runtime.Value, handled bool, err error) {
	return vm.instanceInvokerFn(instance, name, vm.wrapStatefulNativeArgs("", "", args))
}

// CallNativeValue runs the built-in named key, held as a value, for a hosted native.
func (vm *VM) CallNativeValue(key string, args []runtime.Value) (runtime.Value, error) {
	return vm.evalNativeCallWithNames(key, args, nil)
}
