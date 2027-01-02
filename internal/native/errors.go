package native

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"geblang/internal/runtime"
)

var stackFramePattern = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^\s*at\s+(.+?)(?:\s+\((?:line\s+([0-9]+)|(.+):([0-9]+))\))?(?:\s+\[x[0-9]+\])?\s*$`)
})

// UnknownMethodError is the canonical unknown-method text on both backends.
type unknownMethodError struct {
	typeName, method string
	text             string // when set, the whole message
}

func (e unknownMethodError) Error() string {
	if e.text != "" {
		return e.text
	}
	return fmt.Sprintf("unknown method %s.%s", e.typeName, e.method)
}

func UnknownMethodError(typeName, method string) error {
	return unknownMethodError{typeName: typeName, method: method}
}

// UnknownMethodOn names a class of a built-in module, which its type name alone does not; some are functions that make a value.
func UnknownMethodOn(receiver runtime.Value, method string) error {
	switch value := receiver.(type) {
	case runtime.Function:
		if _, name, _ := strings.Cut(value.NativeKey, "."); name != "" && 'A' <= name[0] && name[0] <= 'Z' {
			return unknownMethodError{text: value.NativeKey + " has no method " + method}
		}
	case *runtime.Class:
		return unknownMethodError{text: "unknown static method " + value.Name + "." + method}
	}
	return UnknownMethodError(receiver.TypeName(), method)
}

func IsUnknownMethod(err error) bool {
	_, ok := err.(unknownMethodError)
	return ok
}

// NullReceiverError is the canonical error for any method call on null.
func NullReceiverError(method string) error {
	return runtime.ClassifiedError{Class: "RuntimeError", Message: fmt.Sprintf("cannot call method %s on null", method)}
}

// StaticViaInstanceMessage is the canonical text for a static member reached through an instance.
func StaticViaInstanceMessage(className, name string, field, write bool) string {
	if !field {
		return fmt.Sprintf("%s.%s is a static method; call it as %s.%s", className, name, className, name)
	}
	verb := "read"
	if write {
		verb = "assign"
	}
	return fmt.Sprintf("%s.%s is a static field; %s it as %s.%s", className, name, verb, className, name)
}

// UnboundEnumReceiverError rejects a receiver-first enum method called without a variant of its enum first.
func UnboundEnumReceiverError(enumName, method string, args []runtime.Value) error {
	got := "no arguments"
	if len(args) > 0 {
		got = args[0].TypeName()
	}
	return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s.%s expects a %s variant as its first argument, got %s", enumName, method, enumName, got)}
}

// UnsupportedOperandsError is the canonical bad-binary-operand text on both backends.
func UnsupportedOperandsError(operator, leftType, rightType string) error {
	return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("unsupported operands for %s: %s and %s", operator, leftType, rightType)}
}

func registerErrors(r *Registry) {
	r.Register("errors", "new", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) < 1 || len(args) > 2 {
			return nil, fmt.Errorf("errors.new expects one or two arguments")
		}
		className, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("errors.new: first argument must be a string class name")
		}
		msg := ""
		if len(args) == 2 {
			msgVal, ok := args[1].(runtime.String)
			if !ok {
				return nil, fmt.Errorf("errors.new: second argument must be a string message")
			}
			msg = msgVal.Value
		}
		return runtime.Error{Class: className.Value, Message: msg}, nil
	})

	r.Register("errors", "message", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("errors.message expects one argument")
		}
		err, ok := runtime.AsError(args[0])
		if !ok {
			return nil, fmt.Errorf("errors.message: argument must be an error, got %s", args[0].TypeName())
		}
		return runtime.String{Value: err.Message}, nil
	})

	r.Register("errors", "class", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("errors.class expects one argument")
		}
		err, ok := runtime.AsError(args[0])
		if !ok {
			return nil, fmt.Errorf("errors.class: argument must be an error, got %s", args[0].TypeName())
		}
		return runtime.String{Value: err.Class}, nil
	})

	r.Register("errors", "is", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("errors.is expects two arguments")
		}
		err, ok := runtime.AsError(args[0])
		if !ok {
			return nil, fmt.Errorf("errors.is: first argument must be an error, got %s", args[0].TypeName())
		}
		target, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("errors.is: second argument must be a string class name")
		}
		return runtime.Bool{Value: builtinErrorTypeMatches(err.Class, target.Value)}, nil
	})

	r.Register("errors", "wrap", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("errors.wrap expects two arguments")
		}
		err, ok := runtime.AsError(args[0])
		if !ok {
			return nil, fmt.Errorf("errors.wrap: first argument must be an error, got %s", args[0].TypeName())
		}
		msg, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("errors.wrap: second argument must be a string message")
		}
		wrapped := msg.Value
		if err.Message != "" {
			wrapped = msg.Value + ": " + err.Message
		}
		return runtime.WrapError(err, wrapped), nil
	})

	r.Register("errors", "stackTrace", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("errors.stackTrace expects one argument")
		}
		err, ok := runtime.AsError(args[0])
		if !ok {
			return nil, fmt.Errorf("errors.stackTrace: argument must be an error, got %s", args[0].TypeName())
		}
		return buildErrorStackTrace(err), nil
	})

	r.Register("errors", "frames", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("errors.frames expects one argument")
		}
		err, ok := runtime.AsError(args[0])
		if !ok {
			return nil, fmt.Errorf("errors.frames: argument must be an error, got %s", args[0].TypeName())
		}
		return errorStackFrameList(buildErrorStackTrace(err).Frames), nil
	})

	r.Register("errors", "hasStackTrace", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("errors.hasStackTrace expects one argument")
		}
		err, ok := runtime.AsError(args[0])
		if !ok {
			return nil, fmt.Errorf("errors.hasStackTrace: argument must be an error, got %s", args[0].TypeName())
		}
		return runtime.Bool{Value: err.HasStackTrace()}, nil
	})
}

func builtinErrorTypeMatches(class, target string) bool {
	if target == "" || target == "Error" {
		return true
	}
	for current := class; current != ""; current = builtinErrorParent(current) {
		if current == target {
			return true
		}
	}
	return false
}

func ParseErrorStackTrace(raw string) runtime.ErrorStackTrace {
	trace := runtime.ErrorStackTrace{Raw: raw}
	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		matches := stackFramePattern().FindStringSubmatch(line)
		if matches == nil {
			continue
		}
		frame := runtime.ErrorStackFrame{Function: strings.TrimSpace(matches[1]), File: matches[3]}
		line := matches[2]
		if line == "" {
			line = matches[4]
		}
		if n, err := strconv.ParseInt(line, 10, 64); err == nil {
			frame.Line = n
		}
		trace.Frames = append(trace.Frames, frame)
	}
	return trace
}

// maxFrameExpansion caps how many ErrorStackFrame entries one repeated StackFrame may produce.
const maxFrameExpansion = 100

// buildErrorStackTrace prefers structured TraceFrames; falls back to string parsing.
func buildErrorStackTrace(err runtime.Error) runtime.ErrorStackTrace {
	raw := err.ResolvedStackTrace()
	if len(err.TraceFrames) == 0 {
		if err.TopLevelLine > 0 {
			return runtime.ErrorStackTrace{Raw: raw, Frames: []runtime.ErrorStackFrame{topLevelFrame(err)}}
		}
		return ParseErrorStackTrace(raw)
	}
	// Backends store repeats differently; collapsing first gives both the same capped expansion.
	err.TraceFrames = runtime.CollapseFrames(err.TraceFrames)
	var frames []runtime.ErrorStackFrame
	// innermost frame uses ErrorLine (not CallLine)
	frames = append(frames, errorStackFrameOf(err.TraceFrames[0], err.ErrorLine))
	for _, sf := range err.TraceFrames[1:] {
		frame := errorStackFrameOf(sf, sf.CallLine)
		repeat := sf.Repeat
		if repeat < 1 {
			repeat = 1
		}
		if repeat > maxFrameExpansion {
			repeat = maxFrameExpansion
		}
		for i := 0; i < repeat; i++ {
			frames = append(frames, frame)
		}
	}
	frames = append(frames, topLevelFrame(err))
	return runtime.ErrorStackTrace{Raw: raw, Frames: frames}
}

func topLevelFrame(err runtime.Error) runtime.ErrorStackFrame {
	return errorStackFrameOf(runtime.StackFrame{Name: "<top level>", FrameSource: err.TopLevelSource}, err.TopLevelLine)
}

func errorStackFrameOf(sf runtime.StackFrame, line int) runtime.ErrorStackFrame {
	name := sf.Name
	if name == "" {
		name = "<closure>"
	}
	return runtime.ErrorStackFrame{Function: name, Line: int64(line), Module: sf.Module, File: sf.File, Entry: sf.Entry}
}

func ErrorStackTraceMethod(trace runtime.ErrorStackTrace, name string, args []runtime.Value) (runtime.Value, error) {
	switch name {
	case "frames":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.StackTrace.frames expects no arguments")
		}
		values := make([]runtime.Value, len(trace.Frames))
		for i, frame := range trace.Frames {
			values[i] = frame
		}
		return &runtime.List{Elements: values}, nil
	case "length":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.StackTrace.length expects no arguments")
		}
		return runtime.SmallInt{Value: int64(len(trace.Frames))}, nil
	case "first":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.StackTrace.first expects no arguments")
		}
		if len(trace.Frames) == 0 {
			return runtime.Null{}, nil
		}
		return trace.Frames[0], nil
	case "toList":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.StackTrace.toList expects no arguments")
		}
		return errorStackFrameList(trace.Frames), nil
	case "toString":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.StackTrace.toString expects no arguments")
		}
		return runtime.String{Value: trace.Raw}, nil
	default:
		return nil, fmt.Errorf("errors.StackTrace has no method %s", name)
	}
}

// ErrorInstanceMethod runs a built-in error method on a user error-class instance that does not declare it.
func ErrorInstanceMethod(instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, bool, error) {
	if instance == nil || instance.Err == nil || !IsErrorMethod(name) {
		return nil, false, nil
	}
	err, _ := runtime.AsError(instance)
	value, callErr := ErrorMethod(err, name, args)
	return value, true, callErr
}

// IsErrorMethod reports a method every error value has.
func IsErrorMethod(name string) bool {
	switch name {
	case "getMessage", "getClass", "stackTrace", "frames", "hasStackTrace":
		return true
	}
	return false
}

func ErrorMethod(err runtime.Error, name string, args []runtime.Value) (runtime.Value, error) {
	switch name {
	case "getMessage":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.getMessage expects no arguments", err.Class)
		}
		return runtime.String{Value: err.Message}, nil
	case "getClass":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.getClass expects no arguments", err.Class)
		}
		return runtime.String{Value: err.Class}, nil
	case "stackTrace":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.stackTrace expects no arguments", err.Class)
		}
		return buildErrorStackTrace(err), nil
	case "frames":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.frames expects no arguments", err.Class)
		}
		return errorStackFrameList(buildErrorStackTrace(err).Frames), nil
	case "hasStackTrace":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.hasStackTrace expects no arguments", err.Class)
		}
		return runtime.Bool{Value: err.HasStackTrace()}, nil
	default:
		return nil, fmt.Errorf("%s has no method %s", err.Class, name)
	}
}

func ErrorStackFrameMethod(frame runtime.ErrorStackFrame, name string, args []runtime.Value) (runtime.Value, error) {
	switch name {
	case "function":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.Frame.function expects no arguments")
		}
		return runtime.String{Value: frame.Function}, nil
	case "line":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.Frame.line expects no arguments")
		}
		return runtime.NewInt64(frame.Line), nil
	case "module":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.Frame.module expects no arguments")
		}
		return frameModuleValue(frame), nil
	case "file":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.Frame.file expects no arguments")
		}
		return frameFileValue(frame), nil
	case "toDict":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.Frame.toDict expects no arguments")
		}
		return errorStackFrameDict(frame), nil
	case "toString":
		if len(args) != 0 {
			return nil, fmt.Errorf("errors.Frame.toString expects no arguments")
		}
		file := frame.File
		if frame.Entry {
			file = ""
		}
		return runtime.String{Value: runtime.FormatFrame(frame.Function, file, int(frame.Line))}, nil
	default:
		return nil, fmt.Errorf("errors.Frame has no method %s", name)
	}
}

func errorStackFrameList(frames []runtime.ErrorStackFrame) *runtime.List {
	values := make([]runtime.Value, len(frames))
	for i, frame := range frames {
		values[i] = errorStackFrameDict(frame)
	}
	return &runtime.List{Elements: values}
}

// frameModuleValue is null when the frame records no module; the entry script without a module declaration reports "".
func frameModuleValue(frame runtime.ErrorStackFrame) runtime.Value {
	if frame.Module == "" && !frame.Entry {
		return runtime.Null{}
	}
	return runtime.String{Value: frame.Module}
}

func frameFileValue(frame runtime.ErrorStackFrame) runtime.Value {
	if frame.File == "" {
		return runtime.Null{}
	}
	return runtime.String{Value: frame.File}
}

func errorStackFrameDict(frame runtime.ErrorStackFrame) runtime.Dict {
	functionKey := runtime.String{Value: "function"}
	lineKey := runtime.String{Value: "line"}
	moduleKey := runtime.String{Value: "module"}
	fileKey := runtime.String{Value: "file"}
	order := []string{DictKey(functionKey), DictKey(lineKey), DictKey(moduleKey), DictKey(fileKey)}
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		DictKey(functionKey): {Key: functionKey, Value: runtime.String{Value: frame.Function}},
		DictKey(lineKey):     {Key: lineKey, Value: runtime.NewInt64(frame.Line)},
		DictKey(moduleKey):   {Key: moduleKey, Value: frameModuleValue(frame)},
		DictKey(fileKey):     {Key: fileKey, Value: frameFileValue(frame)},
	}, &order)
}

func builtinErrorParent(class string) string {
	return runtime.BuiltinErrorParent(class)
}
