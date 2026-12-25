package evaluator

import (
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// programHost is a VM calling a native hosted here; its objects run on the variables and lifetime of the call it makes.
type programHost interface {
	NativeCaller() any
	ConversionContext() native.ConversionContext
	DisplayString(value runtime.Value) (string, error)
	InvokeInstanceMethod(instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, bool, error)
	CallNativeValue(key string, args []runtime.Value) (runtime.Value, error)
	RequestCallback(callback runtime.Value) runtime.Value
	OwnedCallback(callback runtime.Value) runtime.Value
}

// nativeCaller is who called a native: a VM, or the evaluator running the program. A native reaches the program's objects only through it.
type nativeCaller struct {
	host programHost
	e    *Evaluator
}

func (e *Evaluator) callerOf(call *ast.CallExpression) nativeCaller {
	if call != nil {
		return e.callerFrom(call.NativeHost)
	}
	return e.callerFrom(nil)
}

// callerFrom reads the caller a native method was given; a call that names none comes from e's own program.
func (e *Evaluator) callerFrom(caller any) nativeCaller {
	switch c := caller.(type) {
	case *Evaluator:
		if c != nil {
			return nativeCaller{e: c}
		}
	case programHost:
		return nativeCaller{host: c, e: e}
	}
	if e.vmDispatcher != nil {
		return nativeCaller{host: e.vmDispatcher, e: e}
	}
	return nativeCaller{e: e}
}

func (c nativeCaller) conversion() native.ConversionContext {
	if c.host != nil {
		return c.host.ConversionContext()
	}
	return c.e.natives.ConversionContext()
}

func (c nativeCaller) display(value runtime.Value) (string, error) {
	if c.host != nil {
		return c.host.DisplayString(value)
	}
	return c.e.displayString(value)
}

// invoke calls the method of instance that accepts args; handled is false when it has none of that name.
func (c nativeCaller) invoke(instance *runtime.Instance, name string, args []runtime.Value) (result runtime.Value, handled bool, err error) {
	if c.host != nil {
		return c.host.InvokeInstanceMethod(instance, name, args)
	}
	methods := lookupMethodOverloads(instance.Class, name)
	if len(methods) == 0 {
		return nil, false, nil
	}
	method, err := selectOverload(instance.Class.Name+"."+name, methods, args)
	if err != nil {
		return nil, true, err
	}
	result, err = c.e.applyFunctionWithThis(method, args, instance)
	return result, true, err
}

// call runs a callback the native received and waits for a task it returns.
func (c nativeCaller) call(callback runtime.Value, args []runtime.Value) (runtime.Value, error) {
	if instance, ok := callback.(*runtime.Instance); ok {
		if result, handled, err := c.invoke(instance, "__invoke", args); handled || err != nil {
			return runtime.SettleTasks(result, err)
		}
	}
	if fn, ok := callback.(runtime.Function); ok && fn.NativeKey != "" && c.host != nil {
		return runtime.SettleTasks(c.host.CallNativeValue(fn.NativeKey, args))
	}
	return runtime.SettleTasks(c.e.callValue(callback, args))
}

// entry identifies the server entry, detached callback or program the call runs in; callbacks inside an entry share it.
func (c nativeCaller) entry() any {
	if c.host != nil {
		if scoped, ok := c.host.NativeCaller().(scopedNativeCaller); ok {
			if scoped.entry != nil {
				return scoped.entry
			}
			return scoped.scope.scope
		}
	}
	return c.e.scope
}

// callerMethod is a native class method that is told who calls it.
func callerMethod(name string, body func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error)) runtime.Function {
	return runtime.Function{
		Name: name,
		Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return body(nil, this, args)
		},
		NativeFrom: body,
	}
}

func syntheticCallFrom(caller any, name string) *ast.CallExpression {
	call := syntheticCall(name)
	call.NativeHost = caller
	return call
}
