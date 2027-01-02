package runtime

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
)

// TypedError is implemented by Go errors that already know the
// Geblang error class they should surface as (e.g. PermissionError,
// ImmutableError). The VM and evaluator check this via errors.As
// before falling back to heuristics so the original error class
// crosses the native-to-script boundary intact.
type TypedError interface {
	error
	ErrorClass() string
}

// ThrownError carries the Geblang error value a script threw.
type ThrownError interface {
	error
	Thrown() Error
}

type ClassifiedError struct {
	Class   string
	Message string
}

func (e ClassifiedError) Error() string      { return e.Message }
func (e ClassifiedError) ErrorClass() string { return e.Class }

// FieldedError is a native error whose fields become readable members of the Geblang error it raises.
type FieldedError interface {
	error
	ErrorFields() map[string]Value
}

// ClassifiedFieldsError is a ClassifiedError carrying fields; a pointer so it stays comparable.
type ClassifiedFieldsError struct {
	Class   string
	Message string
	Fields  map[string]Value
}

func (e *ClassifiedFieldsError) Error() string                 { return e.Message }
func (e *ClassifiedFieldsError) ErrorClass() string            { return e.Class }
func (e *ClassifiedFieldsError) ErrorFields() map[string]Value { return e.Fields }

// Returned by cross-module method dispatch when the target method
// doesn't exist, so callers distinguish "missing" from "ran-and-threw".
type MethodNotFoundError struct {
	Class  string
	Method string
}

func (e *MethodNotFoundError) Error() string {
	return "unknown method " + e.Class + "." + e.Method
}

var builtinErrorClassNames = []string{"Error", "RuntimeError", "TypeError", "ValueError", "IOError", "ParseError", "MatchError", "ImmutableError", "PermissionError", "AssertionError", "FatalError", "TimeoutError", "TlsError", "CancelledError", "MissingFieldError", "LimitError"}

// BuiltinErrorClassNames lists every built-in error class.
func BuiltinErrorClassNames() []string {
	return append([]string(nil), builtinErrorClassNames...)
}

// IsBuiltinErrorClass reports whether name is a built-in error class.
func IsBuiltinErrorClass(name string) bool {
	return name == "Error" || name == "FatalError" || BuiltinErrorParent(name) != ""
}

var builtinErrorClassValues = sync.OnceValue(func() map[string]*Class {
	classes := make(map[string]*Class, len(builtinErrorClassNames))
	var build func(name string) *Class
	build = func(name string) *Class {
		if class, ok := classes[name]; ok {
			return class
		}
		class := &Class{Name: name, Fields: []Field{}, Methods: map[string][]Function{}, StaticMethods: map[string][]Function{}, StaticValues: map[string]Value{}}
		if parent := BuiltinErrorParent(name); parent != "" {
			class.Parent = build(parent)
		}
		classes[name] = class
		return class
	}
	for _, name := range builtinErrorClassNames {
		build(name)
	}
	return classes
})

// BuiltinErrorClass is the class value a built-in error class name refers to, shared by every module and both runtimes.
func BuiltinErrorClass(name string) (*Class, bool) {
	class, ok := builtinErrorClassValues()[name]
	return class, ok
}

// IsErrorClass reports whether class is or descends from a built-in error class.
func IsErrorClass(class *Class) bool {
	for c := class; c != nil; c = c.Parent {
		if c.isBuiltinError() {
			return true
		}
	}
	return false
}

// isBuiltinError reports the built-in error class of its name, copies included, rather than a declared class sharing the name.
func (v *Class) isBuiltinError() bool {
	return !v.Declared && v.DeclaringModule() == "" && IsBuiltinErrorClass(v.Name)
}

// AsError returns the error a value carries: an error value, or the error state of a user error-class instance.
func AsError(v Value) (Error, bool) {
	switch value := v.(type) {
	case Error:
		return value, true
	case *Instance:
		if value == nil || value.Err == nil {
			return Error{}, false
		}
		err := *value.Err
		if value.FieldCount() > 0 {
			err.Fields = value.SharedFieldMap()
		}
		err.Object = value
		return err, true
	}
	return Error{}, false
}

// ErrorObject is the value a thrown error is seen as once caught: its user error-class instance, carrying the throw's trace, or the error itself.
func ErrorObject(err Error) Value {
	if err.Object == nil {
		return err
	}
	state := err
	state.Object, state.Fields = nil, nil
	err.Object.Err = &state
	return err.Object
}

// WrapError is err under a new message, keeping its class, ancestry and fields but not its trace.
func WrapError(err Error, message string) Value {
	state := Error{Class: err.Class, Message: message, Parents: err.Parents, Type: err.Type}
	if err.Object == nil {
		state.Fields = err.Fields
		return state
	}
	source := err.Object
	wrapped := NewInstance(source.Class, make(map[string]Value, source.FieldCount()))
	wrapped.scopes = source.scopes
	wrapped.TypeBindings, wrapped.Frozen, wrapped.ExtraTypeNames, wrapped.Err = source.TypeBindings, source.Frozen, source.ExtraTypeNames, &state
	for name, value := range source.Fields() {
		wrapped.SetField(name, value)
	}
	for name := range source.LockedFields {
		wrapped.LockField(name)
	}
	return wrapped
}

// ErrorMember reads the members every error has: class, name and message.
func ErrorMember(err *Error, name string) (Value, bool) {
	switch name {
	case "class", "name":
		return String{Value: err.Class}, true
	case "message":
		return String{Value: err.Message}, true
	}
	return nil, false
}

// TypeField is the field named type of an object, which `.type` reads in place of the object's type.
func TypeField(v Value) (Value, bool) {
	switch v := v.(type) {
	case *Instance:
		return v.GetField("type")
	case Error:
		field, ok := v.Fields["type"]
		return field, ok
	}
	return nil, false
}

// SetErrorMessage records the message parent(msg) gives an error-class instance under construction.
func (v *Instance) SetErrorMessage(message string) {
	if v.Err == nil {
		v.Err = &Error{Class: v.Class.Name, Type: v.Class}
	}
	v.Err.Message = message
}

// ReflectsErrorAsClass reports a reflect function that, given an error, answers for the error's class as it does for an instance's.
func ReflectsErrorAsClass(fn string) bool {
	switch fn {
	case "class", "className", "parent", "parentClass", "methods", "fields", "interfaces", "staticMethods", "location", "method", "staticMethod", "constructors", "doc", "docs", "resolveClass", "typeParameters", "parentType", "resolveEnum":
		return true
	}
	return false
}

// ReflectedErrorClass is the error whose class fn answers for given v; an error-class instance binds reflect.method itself.
func ReflectedErrorClass(fn string, v Value) (Error, bool) {
	if !ReflectsErrorAsClass(fn) {
		return Error{}, false
	}
	if _, instance := v.(*Instance); instance && fn == "method" {
		return Error{}, false
	}
	return AsError(v)
}

// ReflectsInstanceAsClass reports a reflect function that answers for an instance's class; reflect.class and reflect.method keep the instance.
func ReflectsInstanceAsClass(fn string) bool {
	return fn != "class" && fn != "method" && ReflectsErrorAsClass(fn)
}

// IsBuiltinErrorClassValue reports whether class is a built-in error class value rather than a user class of the same name.
func IsBuiltinErrorClassValue(class *Class) bool {
	return class != nil && class.isBuiltinError()
}

// BuiltinErrorParent is the one source of the built-in error hierarchy: the parent class of a built-in error class, or "" for Error, FatalError, and non-built-ins.
func BuiltinErrorParent(class string) string {
	switch class {
	case "TimeoutError", "TlsError":
		return "IOError"
	case "CancelledError", "LimitError":
		return "RuntimeError"
	case "MissingFieldError":
		return "ValueError"
	case "ParseError":
		return "RuntimeError"
	case "RuntimeError", "TypeError", "ValueError", "IOError", "MatchError", "ImmutableError", "PermissionError", "AssertionError":
		return "Error"
	default:
		return ""
	}
}

// ErrorClassOf is the class value err was constructed from, or nil when errors.new only named one.
func ErrorClassOf(err Error) *Class {
	if err.Type != nil {
		return err.Type
	}
	class, _ := BuiltinErrorClass(err.Class)
	return class
}

// ErrorMatchesExact reports whether err's class is or descends from the one module declares as name.
func ErrorMatchesExact(err Error, module, name string) bool {
	if class := ErrorClassOf(err); class != nil {
		return InstanceClassMatchesExact(class, module, name)
	}
	if module == BuiltinModule && name == "Error" {
		return !err.IsFatal()
	}
	return err.Class == name || slices.Contains(err.Parents, name)
}

// ErrorIsNamed matches err's class and ancestors by name, for callers that hold only a string; a qualified name also has to match the module.
func ErrorIsNamed(err Error, target string) bool {
	module, name := "", target
	if dot := strings.LastIndexByte(target, '.'); dot >= 0 {
		module, name = target[:dot], target[dot+1:]
	}
	if module == "" && name == "Error" {
		return !err.IsFatal()
	}
	class := ErrorClassOf(err)
	if class == nil {
		return err.Class == target || err.Class == name || slices.Contains(err.Parents, name)
	}
	for c := class; c != nil; c = c.Parent {
		if c.Name == name && (module == "" || moduleIdentityEqual(c.IdentityModule(), module)) {
			return true
		}
	}
	return false
}

// ErrorIsClassValue decides assertThrowsOf: a class value is matched by identity, a string by name.
func ErrorIsClassValue(err Error, class Value) bool {
	switch v := class.(type) {
	case *Class:
		return ErrorMatchesExact(err, v.IdentityModule(), v.Name)
	case BytecodeClass:
		return ErrorMatchesExact(err, v.Module, v.Name)
	case String:
		return ErrorIsNamed(err, v.Value)
	}
	return false
}

// ThrownErrorValue is the Geblang error a failed call raised.
func ThrownErrorValue(err error) Error {
	var thrown ThrownError
	if errors.As(err, &thrown) {
		return thrown.Thrown()
	}
	return NewRecoverableError(err)
}

func NewRecoverableError(err error) Error {
	recovered := Error{Class: RecoverableErrorClass(err), Message: recoverableErrorMessage(err)}
	var fielded FieldedError
	if errors.As(err, &fielded) {
		recovered.Fields = fielded.ErrorFields()
	}
	return recovered
}

func RecoverableErrorClass(err error) string {
	var typed TypedError
	if errors.As(err, &typed) {
		return typed.ErrorClass()
	}
	// TimeoutError / TlsError are IOError subclasses, so catch (IOError) still catches them.
	if isTLSError(err) {
		return "TlsError"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "TimeoutError"
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return "TimeoutError"
		}
		return "IOError"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return "IOError"
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return "IOError"
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return "IOError"
	}
	return "RuntimeError"
}

func isTLSError(err error) bool {
	var verify *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	var recordHdr tls.RecordHeaderError
	return errors.As(err, &verify) || errors.As(err, &unknownAuth) ||
		errors.As(err, &invalid) || errors.As(err, &hostname) || errors.As(err, &recordHdr)
}

// recoverableErrorMessage strips the typed-error class prefix so a
// PermissionError that already prefixes its message with the class
// name doesn't get the prefix duplicated when the recoverable error
// is later inspected as "<Class>: <Message>".
func recoverableErrorMessage(err error) string {
	var typed TypedError
	if errors.As(err, &typed) {
		msg := err.Error()
		prefix := typed.ErrorClass() + ": "
		if len(msg) > len(prefix) && msg[:len(prefix)] == prefix {
			return msg[len(prefix):]
		}
		return msg
	}
	return err.Error()
}

// CallRecovering runs f and turns a Go panic into a RuntimeError so one failing task cannot take down the process.
func CallRecovering(f func() (Value, error)) (value Value, err error) {
	defer func() {
		if r := recover(); r != nil {
			value, err = Null{}, ClassifiedError{Class: "RuntimeError", Message: fmt.Sprintf("internal error: %v", r)}
		}
	}()
	return f()
}

// NamedArgsUnsupported is the one message both runtimes raise for named arguments to a callee that has no declared parameter names.
const NamedArgsUnsupported = "named arguments are only supported for Geblang functions and methods"

// ErrorMessageArg validates the optional message an error class without its own constructor takes; given is false when none was passed.
func ErrorMessageArg(class string, args []Value) (message String, given bool, err error) {
	if len(args) > 1 {
		return String{}, false, fmt.Errorf("%s expects zero or one argument", class)
	}
	if len(args) == 0 {
		return String{}, false, nil
	}
	message, ok := args[0].(String)
	if !ok {
		return String{}, false, fmt.Errorf("%s message must be string", class)
	}
	return message, true, nil
}

// ErrorMessageNames rejects any argument name other than message for an error class without its own constructor.
func ErrorMessageNames(class string, names []string) error {
	for _, name := range names {
		if name != "" && !strings.EqualFold(name, "message") {
			return fmt.Errorf("%s has no parameter %s", class, name)
		}
	}
	return nil
}
