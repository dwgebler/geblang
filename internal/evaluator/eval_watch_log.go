package evaluator

import (
	"encoding/json"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// watchWaitPollHook, when set, fires once per watchWait poll iteration (0-based, before the snapshot comparison) so a test can pin a mutation to a specific tick instead of racing an external sleep against the deadline.
var watchWaitPollHook func(iteration int)

func watchSnapshot(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	path, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	return watchSnapshotValue(path), nil
}

func watchWait(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects path, optional timeoutMs, optional intervalMs", call.Callee.String())
	}
	path, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s path must be string", call.Callee.String())
	}
	timeout := int64(30000)
	interval := int64(250)
	if len(args) >= 2 {
		n, ok := native.AsInt64(args[1])
		if !ok {
			return nil, fmt.Errorf("%s timeoutMs must be int", call.Callee.String())
		}
		timeout = n
	}
	if len(args) == 3 {
		n, ok := native.AsInt64(args[2])
		if !ok {
			return nil, fmt.Errorf("%s intervalMs must be int", call.Callee.String())
		}
		interval = n
	}
	if timeout < 0 || interval <= 0 {
		return nil, native.OptionValueError("%s timeoutMs must be >= 0 and intervalMs must be > 0", call.Callee.String())
	}
	before := watchSnapshotValue(path.Value)
	deadline := time.Now().Add(time.Duration(timeout) * time.Millisecond)
	for iteration := 0; ; iteration++ {
		if watchWaitPollHook != nil {
			watchWaitPollHook(iteration)
		}
		after := watchSnapshotValue(path.Value)
		if !watchSnapshotsEqual(before, after) {
			return watchResult(true, before, after), nil
		}
		if time.Now().After(deadline) || timeout == 0 {
			return watchResult(false, before, after), nil
		}
		time.Sleep(time.Duration(interval) * time.Millisecond)
	}
}

func watchSnapshotValue(path string) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "path", runtime.String{Value: path})
	info, err := os.Stat(path)
	if err != nil {
		putDict(entries, "exists", runtime.Bool{Value: false})
		putDict(entries, "size", runtime.NewInt64(0))
		putDict(entries, "mode", runtime.NewInt64(0))
		putDict(entries, "isDir", runtime.Bool{Value: false})
		putDict(entries, "modUnixNano", runtime.NewInt64(0))
		return runtime.DictFromEntries(entries, nil)
	}
	putDict(entries, "exists", runtime.Bool{Value: true})
	putDict(entries, "size", runtime.NewInt64(info.Size()))
	putDict(entries, "mode", runtime.NewInt64(int64(info.Mode().Perm())))
	putDict(entries, "isDir", runtime.Bool{Value: info.IsDir()})
	putDict(entries, "modUnixNano", runtime.NewInt64(info.ModTime().UnixNano()))
	return runtime.DictFromEntries(entries, nil)
}

func watchResult(changed bool, before runtime.Dict, after runtime.Dict) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "changed", runtime.Bool{Value: changed})
	putDict(entries, "before", before)
	putDict(entries, "after", after)
	return runtime.DictFromEntries(entries, nil)
}

func watchSnapshotsEqual(left runtime.Dict, right runtime.Dict) bool {
	for _, key := range []string{"exists", "size", "mode", "isDir", "modUnixNano"} {
		leftValue, _ := dictField(left, key)
		rightValue, _ := dictField(right, key)
		if !valuesEqualSimple(leftValue, rightValue) {
			return false
		}
	}
	return true
}

// watchHandle owns an fsnotify watcher and the dispatch goroutine that
// invokes the user's callback on each event. The done channel is
// closed by stopWatchHandle to unblock the goroutine; the WaitGroup
// lets stop callers wait for in-flight callbacks to finish so reads
// from the parent goroutine happen-after the last callback write.
type watchHandle struct {
	watcher *fsnotify.Watcher
	done    chan struct{}
	wg      sync.WaitGroup
	stopped bool
}

// fsnotifyEventType maps fsnotify's bitmask to the protocol's
// "create" | "write" | "remove" | "rename" | "chmod" string.
func fsnotifyEventType(op fsnotify.Op) string {
	switch {
	case op.Has(fsnotify.Create):
		return "create"
	case op.Has(fsnotify.Write):
		return "write"
	case op.Has(fsnotify.Remove):
		return "remove"
	case op.Has(fsnotify.Rename):
		return "rename"
	case op.Has(fsnotify.Chmod):
		return "chmod"
	default:
		return "unknown"
	}
}

func (e *Evaluator) watchStart(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects path, callback, optional options", call.Callee.String())
	}
	path, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s path must be string", call.Callee.String())
	}
	callback, ok := callbackFunction(args[1])
	if !ok {
		return nil, fmt.Errorf("%s callback must be a function", call.Callee.String())
	}
	recursive := false
	if len(args) == 3 {
		opts, ok := args[2].(runtime.Dict)
		if !ok {
			return nil, fmt.Errorf("%s options must be a dict", call.Callee.String())
		}
		if value, found := dictField(opts, "recursive"); found {
			b, ok := value.(runtime.Bool)
			if !ok {
				return nil, fmt.Errorf("%s options.recursive must be bool", call.Callee.String())
			}
			recursive = b.Value
		}
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if recursive {
		if err := filepath.Walk(path.Value, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return watcher.Add(p)
			}
			return nil
		}); err != nil {
			_ = watcher.Close()
			return nil, err
		}
	} else {
		if err := watcher.Add(path.Value); err != nil {
			_ = watcher.Close()
			return nil, err
		}
	}
	handle := &watchHandle{watcher: watcher, done: make(chan struct{})}
	e.watchMu.Lock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.watches)[id] = handle
	e.watchMu.Unlock()
	handle.wg.Add(1)
	runtime.AsyncEnter()
	go func() {
		defer runtime.AsyncLeave()
		defer handle.wg.Done()
		e.dispatchWatchEvents(handle, callback)
	}()
	return native.WatcherHandle.Value(id), nil
}

// dispatchWatchEvents loops on the fsnotify channels until the handle
// is stopped, invoking the user's callback for each event. The
// callback runs in a child evaluator (for stack-frame isolation
// across goroutines) but the closure itself is NOT cloned, so
// mutations to captured globals propagate back to the parent. The
// `async.run` callback pattern uses the same approach.
func (e *Evaluator) dispatchWatchEvents(handle *watchHandle, callback runtime.Function) {
	child := e.childForCallback()
	defer child.Cleanup()
	defer child.startDebugThread("watch callback")()
	for {
		select {
		case event, ok := <-handle.watcher.Events:
			if !ok {
				return
			}
			eventDict := runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
			putDictV(eventDict, "path", runtime.String{Value: event.Name})
			putDictV(eventDict, "type", runtime.String{Value: fsnotifyEventType(event.Op)})
			_, _ = runtime.CallRecovering(func() (runtime.Value, error) { return child.applyCallback(callback, []runtime.Value{eventDict}) })
		case _, ok := <-handle.watcher.Errors:
			if !ok {
				return
			}
		case <-handle.done:
			return
		}
	}
}

func (e *Evaluator) watchStop(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a watch handle", call.Callee.String())
	}
	id, err := native.WatcherHandle.ID(args[0])
	if err != nil {
		return nil, err
	}
	e.watchMu.Lock()
	handle, ok := e.watches[id]
	if ok {
		delete(e.watches, id)
		e.releaseHandle(id)
	}
	e.watchMu.Unlock()
	if !ok {
		return runtime.Null{}, nil
	}
	return runtime.Null{}, stopWatchHandle(handle)
}

func stopWatchHandle(handle *watchHandle) error {
	if handle == nil || handle.stopped {
		return nil
	}
	handle.stopped = true
	close(handle.done)
	err := handle.watcher.Close()
	// Wait for the dispatch goroutine to finish its current callback
	// (and exit) before returning, so the caller's subsequent reads
	// from any callback-touched state happen after the last write.
	handle.wg.Wait()
	return err
}

func (e *Evaluator) logStdout(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	level, err := logLevelOption(call, args, 0)
	if err != nil {
		return nil, err
	}
	return e.registerLeveledLogger(e.callOwner(call), &loggerHandle{target: "stdout", writer: e.stdout}, level), nil
}

func (e *Evaluator) logStderr(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	level, err := logLevelOption(call, args, 0)
	if err != nil {
		return nil, err
	}
	return e.registerLeveledLogger(e.callOwner(call), &loggerHandle{target: "stderr", writer: e.stderr}, level), nil
}

func (e *Evaluator) logFile(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	level, err := logLevelOption(call, args, 1)
	if err != nil {
		return nil, err
	}
	path, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s path must be string", call.Callee.String())
	}
	file, err := os.OpenFile(path.Value, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return nil, err
	}
	return e.registerLeveledLogger(e.callOwner(call), &loggerHandle{target: path.Value, writer: file, closer: file}, level), nil
}

// logToStream returns a logger that writes JSON log lines to the
// given IOStream. Accepts either a raw IOStream native handle or
// an IOStream class instance (the wrapper from stdlib/streams.gb).
// The stream's lifetime is owned by the caller - closing the
// logger does NOT close the underlying stream, so the same stream
// can back multiple loggers or remain open for non-log traffic
// after the logger is discarded.
func (e *Evaluator) logToStream(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	level, err := logLevelOption(call, args, 1)
	if err != nil {
		return nil, err
	}
	streamValue := args[0]
	if inst, ok := streamValue.(*runtime.Instance); ok {
		// Unwrap a streams.IOStream class instance by reading its
		// `handle` field.
		if h, ok := inst.GetField("handle"); ok {
			streamValue = h
		}
	}
	stream, err := e.ioStreamHandle(streamValue)
	if err != nil {
		return nil, err
	}
	if stream.writer == nil {
		return nil, fmt.Errorf("%s stream is not writable", call.Callee.String())
	}
	return e.registerLeveledLogger(e.callOwner(call), &loggerHandle{target: stream.name, writer: stream.writer}, level), nil
}

func (e *Evaluator) logCustom(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	level, err := logLevelOption(call, args, 1)
	if err != nil {
		return nil, err
	}
	handler, ok := args[0].(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("%s handler must be object", call.Callee.String())
	}
	if _, ok := lookupMethod(handler.Class, "handle"); !ok {
		return nil, fmt.Errorf("%s handler must implement handle(level, message, fields)", call.Callee.String())
	}
	runtime.ShareUncopied(handler)
	return e.registerLeveledLogger(e.callOwner(call), &loggerHandle{target: handler.Class.Name, handler: handler}, level), nil
}

func (e *Evaluator) logInfo(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	return e.logMessage(call, args, "info")
}

func (e *Evaluator) logWarn(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	return e.logMessage(call, args, "warn")
}

func (e *Evaluator) logError(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	return e.logMessage(call, args, "error")
}

func (e *Evaluator) logDebug(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	return e.logMessage(call, args, "debug")
}

func (e *Evaluator) logMessage(call *ast.CallExpression, args []runtime.Value, level string) (runtime.Value, error) {
	// Shorthand forms: `log.info("msg")` and `log.info("msg", {fields})`
	// route through a process-default stderr logger (created lazily). The
	// long form `log.info(logger, "msg" [, {fields}])` keeps existing
	// behaviour.
	if len(args) >= 1 {
		if _, isString := args[0].(runtime.String); isString {
			return e.logShorthand(call, args, level)
		}
	}
	if len(args) != 2 && len(args) != 3 {
		return nil, fmt.Errorf("%s expects logger, message, and optional fields", call.Callee.String())
	}
	logger, err := e.loggerHandle(args[0])
	if err != nil {
		return nil, err
	}
	if logLevelRanks[level] < int(logger.minLevel.Load()) {
		return runtime.Null{}, nil
	}
	message, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s message must be string", call.Callee.String())
	}
	fields := runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	if len(args) == 3 {
		var ok bool
		fields, ok = args[2].(runtime.Dict)
		if !ok {
			return nil, fmt.Errorf("%s fields must be dict", call.Callee.String())
		}
	}
	if logger.handler != nil {
		result, _, err := e.callerOf(call).invoke(logger.handler, "handle", []runtime.Value{runtime.String{Value: level}, message, fields})
		_, err = runtime.SettleTasks(result, err)
		return runtime.Null{}, err
	}
	line, err := formatLogLine(e.callerOf(call).conversion(), level, message.Value, fields)
	if err != nil {
		return nil, err
	}
	if logger.leveled != nil {
		return runtime.Null{}, logger.leveled.WriteLevel(level, line)
	}
	_, err = io.WriteString(logger.writer, line+"\n")
	return runtime.Null{}, err
}

// logShorthand handles `log.<level>("msg")` and `log.<level>("msg",
// {fields})` by writing to a lazily-created default stderr logger.
func (e *Evaluator) logShorthand(call *ast.CallExpression, args []runtime.Value, level string) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects message and optional fields", call.Callee.String())
	}
	if threshold, ok := logLevelRanks[strings.ToLower(os.Getenv("GEBLANG_LOG_LEVEL"))]; ok && logLevelRanks[level] < threshold {
		return runtime.Null{}, nil
	}
	message, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s message must be string", call.Callee.String())
	}
	fields := runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	if len(args) == 2 {
		var ok bool
		fields, ok = args[1].(runtime.Dict)
		if !ok {
			return nil, fmt.Errorf("%s fields must be dict", call.Callee.String())
		}
	}
	line, err := formatLogLine(e.callerOf(call).conversion(), level, message.Value, fields)
	if err != nil {
		return nil, err
	}
	_, err = io.WriteString(e.stderr, line+"\n")
	return runtime.Null{}, err
}

func (e *Evaluator) logClose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	handle, err := logHandleID(args[0])
	if err != nil {
		return nil, err
	}
	e.logMu.Lock()
	logger, ok := e.loggers[handle]
	if ok {
		delete(e.loggers, handle)
		e.releaseHandle(handle)
	}
	e.logMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown logger handle %d", handle)
	}
	if logger.closer != nil {
		return runtime.Null{}, logger.closer.Close()
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) registerLogger(owner *Evaluator, logger *loggerHandle) runtime.Value {
	e.logMu.Lock()
	defer e.logMu.Unlock()
	hid := e.newHandleIDFor(owner)
	ensureMap(&e.loggers)[hid] = logger
	return runtime.NativeObject{Kind: "Logger", ID: hid}
}

// loggerMethod runs logger.info(...) and friends as the matching log module function with the logger first.
func (e *Evaluator) loggerMethod(caller any, logger runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error) {
	call := syntheticCallFrom(caller, "Logger."+name)
	withLogger := append([]runtime.Value{logger}, args...)
	switch name {
	case "info", "warn", "error", "debug":
		if len(args) < 1 || len(args) > 2 {
			return nil, fmt.Errorf("Logger.%s expects message and optional fields", name)
		}
		if _, ok := args[0].(runtime.String); !ok {
			return nil, fmt.Errorf("Logger.%s message must be string", name)
		}
		return e.logMessage(call, withLogger, name)
	case "close":
		if len(args) != 0 {
			return nil, fmt.Errorf("Logger.close expects no arguments")
		}
		return e.logClose(call, withLogger)
	case "setLevel":
		if len(args) != 1 {
			return nil, fmt.Errorf("Logger.setLevel expects a level name")
		}
		name, ok := args[0].(runtime.String)
		rank, known := logLevelRanks[strings.ToLower(name.Value)]
		if !ok || !known {
			return nil, fmt.Errorf("Logger.setLevel level must be debug, info, warn or error")
		}
		handle, err := e.loggerHandle(logger)
		if err != nil {
			return nil, err
		}
		handle.minLevel.Store(int32(rank))
		return runtime.Null{}, nil
	case "level":
		if len(args) != 0 {
			return nil, fmt.Errorf("Logger.level expects no arguments")
		}
		handle, err := e.loggerHandle(logger)
		if err != nil {
			return nil, err
		}
		return runtime.String{Value: logLevelNames[handle.minLevel.Load()]}, nil
	}
	return nil, fmt.Errorf("Logger has no method %s", name)
}

func (e *Evaluator) loggerHandle(value runtime.Value) (*loggerHandle, error) {
	handle, err := logHandleID(value)
	if err != nil {
		return nil, err
	}
	e.logMu.Lock()
	logger, ok := e.loggers[handle]
	e.logMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown logger handle %d", handle)
	}
	return logger, nil
}

func logHandleID(value runtime.Value) (int64, error) {
	if logger, ok := value.(runtime.NativeObject); ok && logger.Kind == "Logger" {
		return logger.ID, nil
	}
	return 0, fmt.Errorf("logger must be a Logger")
}

func formatLogLine(ctx native.ConversionContext, level string, message string, fields runtime.Dict) (string, error) {
	entries := map[string]any{
		"level":   level,
		"message": message,
		"time":    time.Now().UTC().Format(time.RFC3339Nano),
	}
	fieldValues, err := native.EncodeJSONValueCtx(ctx, fields)
	if err != nil {
		return "", err
	}
	entries["fields"] = json.RawMessage(fieldValues)
	data, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

var logLevelRanks = map[string]int{"debug": 0, "info": 1, "warn": 2, "error": 3}

var logLevelNames = []string{"debug", "info", "warn", "error"}

func (e *Evaluator) registerLeveledLogger(owner *Evaluator, logger *loggerHandle, level int) runtime.Value {
	logger.minLevel.Store(int32(level))
	return e.registerLogger(owner, logger)
}

// logLevelOption reads the optional trailing {"level": name} dict that follows a constructor's fixed arguments.
func logLevelOption(call *ast.CallExpression, args []runtime.Value, fixed int) (int, error) {
	if len(args) == fixed {
		return 0, nil
	}
	if len(args) != fixed+1 {
		return 0, fmt.Errorf("%s expects %d argument(s) and an optional options dict", call.Callee.String(), fixed)
	}
	opts, ok := args[fixed].(runtime.Dict)
	if !ok {
		return 0, fmt.Errorf("%s options must be a dict", call.Callee.String())
	}
	return logLevelFromOptions(call, opts)
}

func logLevelFromOptions(call *ast.CallExpression, opts runtime.Dict) (int, error) {
	value, found := dictField(opts, "level")
	if !found {
		return 0, nil
	}
	name, ok := value.(runtime.String)
	rank, known := logLevelRanks[strings.ToLower(name.Value)]
	if !ok || !known {
		return 0, fmt.Errorf("%s options.level must be debug, info, warn or error", call.Callee.String())
	}
	return rank, nil
}
