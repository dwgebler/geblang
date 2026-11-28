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

// Returned by cross-module method dispatch when the target method
// doesn't exist, so callers distinguish "missing" from "ran-and-threw".
type MethodNotFoundError struct {
	Class  string
	Method string
}

func (e *MethodNotFoundError) Error() string {
	return "unknown method " + e.Class + "." + e.Method
}

var builtinErrorClassNames = []string{"Error", "RuntimeError", "TypeError", "ValueError", "IOError", "ParseError", "MatchError", "ImmutableError", "PermissionError", "AssertionError", "FatalError", "TimeoutError", "TlsError", "CancelledError"}

// BuiltinErrorClassNames lists every built-in error class.
func BuiltinErrorClassNames() []string {
	return append([]string(nil), builtinErrorClassNames...)
}

// IsBuiltinErrorClass reports whether name is a built-in error class.
func IsBuiltinErrorClass(name string) bool {
	for _, builtin := range builtinErrorClassNames {
		if builtin == name {
			return true
		}
	}
	return false
}

// BuiltinErrorParent is the one source of the built-in error hierarchy: the parent class of a built-in error class, or "" for Error, FatalError, and non-built-ins.
func BuiltinErrorParent(class string) string {
	switch class {
	case "TimeoutError", "TlsError":
		return "IOError"
	case "CancelledError":
		return "RuntimeError"
	case "RuntimeError", "TypeError", "ValueError", "IOError", "ParseError", "MatchError", "ImmutableError", "PermissionError", "AssertionError":
		return "Error"
	default:
		return ""
	}
}

// ErrorValueIsA reports whether an error value's class, recorded ancestors or built-in ancestors include target.
func ErrorValueIsA(err Error, target string, equal func(a, b string) bool) bool {
	if equal(err.Class, target) {
		return true
	}
	if len(err.Parents) > 0 {
		for _, parent := range err.Parents {
			if equal(parent, target) {
				return true
			}
		}
		return false
	}
	for current := BuiltinErrorParent(err.Class); current != ""; current = BuiltinErrorParent(current) {
		if equal(current, target) {
			return true
		}
	}
	return false
}

func NewRecoverableError(err error) Error {
	return Error{Class: RecoverableErrorClass(err), Message: recoverableErrorMessage(err)}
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
