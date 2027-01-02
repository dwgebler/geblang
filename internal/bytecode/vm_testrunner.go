package bytecode

import (
	"errors"
	"fmt"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"sort"
	"strings"
)

// nativePatchController is implemented by the bridge evaluator so the runner can roll back test.mock patches on the stateful registry (stateful natives dispatch through it) alongside the VM's own.
type nativePatchController interface {
	NativeSnapshot() map[string]native.Function
	RestoreNatives(snapshot map[string]native.Function)
}

// cleanTestError mirrors the evaluator's thrownError: Error() is the clean Inspect() message, and the carried runtime.Error supplies the full frame trace, so VM-runner failures read the same as the evaluator instead of the rendered "uncaught ..." blob.
type cleanTestError struct{ err runtime.Error }

func (e cleanTestError) Error() string { return e.err.Inspect() }

// normalizeTestError converts a VM boundary fault (typed throw or plain runtime fault) into a cleanTestError; other errors pass through unchanged. A method entered directly from the runner has no in-VM call instruction, so topLevelLine (the test.run call site) stands in for the otherwise-absent top-level frame line, matching the evaluator.
func normalizeTestError(err error, topLevelLine int) error {
	if err == nil {
		return nil
	}
	var exit ExitError
	if errors.As(err, &exit) {
		return runtime.TestExitError{Code: exit.Code}
	}
	if fault, ok := boundaryFaultToError(err); ok {
		if fault.TopLevelLine == 0 && !fault.CallerLinked {
			fault.TopLevelLine = topLevelLine
		}
		return cleanTestError{err: fault}
	}
	return err
}

// testConstructorFailure is the failure every affected test reports when a test class cannot be constructed, or nil.
func testConstructorFailure(err error, topLevelLine int) error {
	if err == nil {
		return nil
	}
	if exit := runtime.TestConstructorExit(err); exit != nil {
		return exit
	}
	return fmt.Errorf("constructor: %w", normalizeTestError(err, topLevelLine))
}

type testAncestorKey struct {
	loader ModuleLoader
	class  string
}

func (vm *VM) hasTestAncestor(classInfo *ClassInfo) bool {
	meta := vm.chunk.sharedMeta
	key := testAncestorKey{loader: vm.moduleLoader, class: classInfo.Name}
	if meta != nil {
		if cached, ok := meta.testAncestors.Load(key); ok {
			return cached.(bool)
		}
	}
	result, settled := vm.walkTestAncestor(classInfo)
	if settled && meta != nil {
		meta.testAncestors.Store(key, result)
	}
	return result
}

// walkTestAncestor reports settled=false when a cross-module parent could not be resolved yet, so the answer is not cached.
func (vm *VM) walkTestAncestor(classInfo *ClassInfo) (bool, bool) {
	chunk := &vm.chunk
	for depth := 0; depth < 64; depth++ {
		if classInfo.ParentIndex >= 0 {
			if int(classInfo.ParentIndex) >= len(chunk.Classes) {
				return false, true
			}
			classInfo = &chunk.Classes[classInfo.ParentIndex]
			continue
		}
		if strings.EqualFold(classInfo.ParentName, "test.Test") {
			return true, true
		}
		if _, _, qualified := splitQualifiedClassName(classInfo.ParentName); !qualified || vm.moduleLoader == nil {
			return false, true
		}
		next, parent, ok := vm.crossModuleParentClass(classInfo)
		if !ok {
			return false, false
		}
		chunk, classInfo = next, parent
	}
	return false, false
}

func (vm *VM) assertThrowsOfImpl(args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, fmt.Errorf("Test.assertThrowsOf expects (callable, classOrName[, expectedSubstring[, message]])")
	}
	if !vm.isCallableValue(args[0]) && !runtime.IsClassValue(args[0]) {
		return nil, fmt.Errorf("Test.assertThrowsOf expects a callable as the first argument")
	}
	expectedClass, err := classNameFromArgValue(args[1])
	if err != nil {
		return nil, fmt.Errorf("Test.assertThrowsOf: %w", err)
	}
	var expectedSub string
	if len(args) == 3 {
		s, ok := args[2].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("Test.assertThrowsOf: third argument must be a string substring")
		}
		expectedSub = s.Value
	}
	_, err = vm.invokeAssertedCallable(args[0])
	if err == nil {
		return nil, runtime.AssertionFailure("expected callable to throw %s, but it returned normally", expectedClass)
	}
	if isExitError(err) {
		return nil, err
	}
	text := thrownErrorText(err)
	if !runtime.ErrorIsClassValue(runtime.ThrownErrorValue(err), args[1]) {
		return nil, runtime.AssertionFailure("expected %s, got %s", expectedClass, text)
	}
	if expectedSub != "" && !strings.Contains(text, expectedSub) {
		return nil, runtime.AssertionFailure("expected error containing %q, got %q", expectedSub, text)
	}
	return runtime.Null{}, nil
}

// isExitError keeps sys.exit from counting as the expected throw.
func isExitError(err error) bool {
	_, ok := runtime.SysExitCode(err)
	return ok
}

func classNameFromArgValue(v runtime.Value) (string, error) {
	switch x := v.(type) {
	case runtime.String:
		return x.Value, nil
	case *runtime.Class:
		return x.Name, nil
	case runtime.BytecodeClass:
		return x.Name, nil
	}
	return "", fmt.Errorf("expected class value or class name string, got %s", v.TypeName())
}

// thrownErrorText is "Class: message" for a thrown error, without the uncaught header or trace, matching the evaluator.
func thrownErrorText(err error) string {
	if thrown, ok := boundaryFaultToError(err); ok {
		return thrown.Class + ": " + thrown.Message
	}
	return err.Error()
}

// assertThrowsImpl mirrors the evaluator's assertThrows so VM-mode
// tests can use the same helper. Signature:
// assertThrows(callable) or assertThrows(callable, expectedSubstring).
// invokeAssertedCallable calls a class the way a call expression does, constructing it; other callables go through callCallable.
func (vm *VM) invokeAssertedCallable(callable runtime.Value) (runtime.Value, error) {
	if !runtime.IsClassValue(callable) {
		return runtime.SettleTasks(vm.callCallable(callable, nil))
	}
	constants, wrapper := invokeWrapper(callable, nil)
	return runtime.SettleTasks(vm.runWrapperHosted(constants, wrapper, false, nil, nil, traceLink{}))
}

func (vm *VM) assertThrowsImpl(args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("Test.assertThrows expects (callable[, expectedSubstring[, message]])")
	}
	if !vm.isCallableValue(args[0]) && !runtime.IsClassValue(args[0]) {
		return nil, fmt.Errorf("Test.assertThrows expects a callable as the first argument")
	}
	var expectedSub string
	if len(args) == 2 {
		s, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("Test.assertThrows: second argument must be a string substring")
		}
		expectedSub = s.Value
	}
	_, err := vm.invokeAssertedCallable(args[0])
	if err == nil {
		return nil, runtime.AssertionFailure("expected callable to throw, but it returned normally")
	}
	if isExitError(err) {
		return nil, err
	}
	if text := thrownErrorText(err); expectedSub != "" && !strings.Contains(text, expectedSub) {
		return nil, runtime.AssertionFailure("expected error containing %q, got %q", expectedSub, text)
	}
	return runtime.Null{}, nil
}

// HasInstanceMethod reports whether instance has a method with the given name,
// including methods inherited from a builtin parent class like test.Test.
func (vm *VM) HasInstanceMethod(instance *runtime.Instance, name string) bool {
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return false
	}
	if _, ok := vm.lookupMethod(classInfo, name); ok {
		return true
	}
	if vm.crossModuleChainHasMethod(vm.curMod.Chunk, *classInfo, strings.ToLower(name)) {
		return true
	}
	_, handled, _ := vm.callBuiltinParentMethod(classInfo, instance, name, nil)
	return handled
}

// crossModuleChainHasMethod follows parents declared in other modules, which ParentIndex cannot reach.
func (vm *VM) crossModuleChainHasMethod(chunk Chunk, info ClassInfo, lowered string) bool {
	for depth := 0; depth < 64; depth++ {
		if _, ok := info.Methods[lowered]; ok {
			return true
		}
		if info.ParentIndex >= 0 {
			if int(info.ParentIndex) >= len(chunk.Classes) {
				return false
			}
			info = chunk.Classes[info.ParentIndex]
			continue
		}
		next, parent, ok := vm.crossModuleParentClass(&info)
		if !ok {
			return false
		}
		chunk, info = *next, *parent
	}
	return false
}

// PatchNative installs a registry override so subsequent calls
// to `module.name` dispatch through `fn` instead of the originally
// registered native. Used by test.mock; the evaluator pairs this
// with NativeSnapshot / RestoreNatives so patches roll back at
// @test method boundaries.
func (vm *VM) PatchNative(module, name string, fn native.Function) {
	vm.natives.Patch(module, name, fn)
	vm.invalidateNativeCache()
}

// UnpatchNative removes a single patch.
func (vm *VM) UnpatchNative(module, name string) {
	vm.natives.Unpatch(module, name)
	vm.invalidateNativeCache()
}

// NativeSnapshot returns the active patch map.
func (vm *VM) NativeSnapshot() map[string]native.Function {
	return vm.natives.Snapshot()
}

// RestoreNatives replaces the active patch map; nil clears every patch.
func (vm *VM) RestoreNatives(snapshot map[string]native.Function) {
	vm.natives.Restore(snapshot)
	vm.invalidateNativeCache()
}

// invalidateNativeCache drops the per-name fast path so a patch change is not bypassed by a stale entry.
func (vm *VM) invalidateNativeCache() {
	for i := range vm.nativeCache {
		vm.nativeCache[i] = nil
	}
}

// RunTestClass runs all @test-decorated methods on a bytecode class and returns their outcome.
func (vm *VM) RunTestClass(host any, class runtime.BytecodeClass, tagFilter []string, methodFilter []string, nameFilter []string) (*native.TestRun, error) {
	caller, ok := host.(*VM)
	if !ok {
		caller = vm
	}
	// The main program may be running on vm while a task calls test.run, which then needs a worker of its own.
	if (class.Module != vm.moduleName || caller.traceBody() != 0) && vm.moduleLoader != nil {
		// The class's module may be the one calling, which is then entered again from this line.
		line := caller.callSiteLine
		caller.callSiteLine = caller.nativeCallLine
		defer func() { caller.callSiteLine = line }()
		return vm.moduleLoader.RunModuleTestClass(class, tagFilter, methodFilter, nameFilter, caller)
	}
	return vm.RunTestClassAt(caller, class.Index, tagFilter, methodFilter, nameFilter)
}

// callerTrace is the trace of suspended code, captured because the VM that ran it may be running something else.
type callerTrace struct {
	frames    []runtime.StackFrame
	topLine   int
	topSource runtime.FrameSource
}

// standIn is a VM that runs nothing and continues traces and the call depth from vm's current native call.
func (vm *VM) standIn() *VM {
	frames, topLine, _, topSource := vm.snapshotTrace()
	if len(frames) > 0 {
		frames[0].CallLine = vm.nativeCallLine
	} else {
		topLine, topSource = vm.nativeCallLine, vm.traceSource()
	}
	standIn := &VM{callSiteLine: vm.nativeCallLine, runBody: vm.traceBody(), callerTrace: &callerTrace{frames: frames, topLine: topLine, topSource: topSource}}
	standIn.continueCallDepth(vm)
	return standIn
}

func (vm *VM) RunTestClassAt(caller *VM, classIndex int64, tagFilter []string, methodFilter []string, nameFilter []string) (*native.TestRun, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	classInfo := vm.chunk.Classes[classIndex]

	// Every trace and call depth of the run continues from the code that called test.run.
	outer, topLevelLine := caller.standIn(), caller.nativeCallLine

	tagSet := map[string]bool{}
	for _, t := range tagFilter {
		tagSet[strings.ToLower(t)] = true
	}

	// callKey is the lookup key; displayName is used in failure messages.
	type testMethod struct {
		callKey     string
		displayName string
		skip        bool
		skipReason  string
		tables      []string
	}
	var testMethods []testMethod
	seenMethods := map[string]bool{}

	var collectMethods func(chunk Chunk, info ClassInfo)
	collectMethods = func(chunk Chunk, info ClassInfo) {
		for _, methodKey := range methodKeysInSourceOrder(chunk, info) {
			indices := info.Methods[methodKey]
			if seenMethods[methodKey] {
				continue
			}
			decs := info.MethodDecorators[methodKey]
			hasTest := false
			for _, dec := range decs {
				if strings.EqualFold(dec.Name, "test") {
					hasTest = true
					break
				}
			}
			if !hasTest {
				continue
			}
			if len(tagSet) > 0 {
				hasTag := false
				for _, dec := range decs {
					if strings.EqualFold(dec.Name, "tag") {
						for _, arg := range dec.Args {
							if s, ok := arg.(runtime.String); ok && tagSet[strings.ToLower(s.Value)] {
								hasTag = true
							}
						}
					}
				}
				if !hasTag {
					continue
				}
			}
			seenMethods[methodKey] = true
			displayName := methodKey
			if len(indices) > 0 && indices[0] >= 0 && int(indices[0]) < len(chunk.Functions) {
				if n := chunk.Functions[indices[0]].Name; n != "" {
					// Function names are stored as "ClassName.methodname" - strip class prefix.
					if dotIdx := strings.LastIndex(n, "."); dotIdx >= 0 {
						displayName = n[dotIdx+1:]
					} else {
						displayName = n
					}
				}
			}
			if !native.TestMethodSelected(methodFilter, nameFilter, classInfo.Name, displayName) {
				continue
			}
			skip := false
			skipReason := ""
			var tables []string
			for _, dec := range decs {
				if strings.EqualFold(dec.Name, "cases") {
					table := ""
					if len(dec.Args) > 0 {
						if s, ok := dec.Args[0].(runtime.String); ok {
							table = s.Value
						}
					}
					tables = append(tables, native.TestTableName(len(dec.Args), table))
				}
				if strings.EqualFold(dec.Name, "skip") {
					skip = true
					if len(dec.Args) > 0 {
						if s, ok := dec.Args[0].(runtime.String); ok {
							skipReason = s.Value
						}
					}
				}
			}
			testMethods = append(testMethods, testMethod{callKey: methodKey, displayName: displayName, skip: skip, skipReason: skipReason, tables: tables})
		}
		if info.ParentIndex >= 0 && int(info.ParentIndex) < len(chunk.Classes) {
			collectMethods(chunk, chunk.Classes[info.ParentIndex])
		} else if parentChunk, parentInfo, ok := vm.crossModuleParentClass(&info); ok {
			collectMethods(*parentChunk, *parentInfo)
		}
	}
	collectMethods(vm.chunk, classInfo)
	if len(testMethods) == 0 && (len(tagFilter) > 0 || len(methodFilter) > 0 || len(nameFilter) > 0) {
		return &native.TestRun{Class: classInfo.Name}, nil
	}

	// Enter test methods directly on this VM (not a runWrapper callVM) so they observe normal top-level state: async functions used as values wrap in a Task (the wrapper VM forces syncMode), and test.mock patches on this VM's registry are visible to the body.
	call := func(this *runtime.Instance, name string, args []runtime.Value, names []string) (runtime.Value, error) {
		defer vm.enterFrom(outer)()
		if len(names) > 0 {
			return runtime.SettleTasks(vm.CallMethodFastNamed(this, name, args, names))
		}
		return runtime.SettleTasks(vm.CallMethodFast(this, name, args))
	}
	methods := make([]native.TestMethod, len(testMethods))
	for i, m := range testMethods {
		methods[i] = native.TestMethod{
			Name:       m.displayName,
			Skip:       m.skip,
			SkipReason: m.skipReason,
			Tables:     m.tables,
			Call: func(this *runtime.Instance, args []runtime.Value, names []string) error {
				_, err := call(this, m.callKey, args, names)
				return err
			},
		}
	}
	return native.RunTestMethods(classInfo.Name, methods, native.TestDriver{
		Construct: func() (*runtime.Instance, error) {
			value, err := vm.constructClassLinked(classIndex, nil, traceLink{host: outer, line: topLevelLine, sameGoroutine: true})
			instance, ok := value.(*runtime.Instance)
			if err == nil && !ok {
				err = fmt.Errorf("ConstructClass did not return an instance")
			}
			if err != nil {
				return nil, testConstructorFailure(err, topLevelLine)
			}
			return instance, nil
		},
		Hook: func(this *runtime.Instance, name string) error {
			if !vm.HasInstanceMethod(this, name) {
				return nil
			}
			_, err := call(this, name, nil, nil)
			return err
		},
		Table: func(this *runtime.Instance, name string) (runtime.Value, bool, error) {
			if vm.HasInstanceMethod(this, name) {
				rows, err := call(this, name, nil, nil)
				return rows, true, err
			}
			if vm.memberOverloadCount(vm.moduleName, classInfo.Name, name, true) == 0 {
				return nil, false, nil
			}
			defer vm.enterFrom(outer)()
			rows, err := runtime.SettleTasks(vm.CallStaticMethodFast(classIndex, name, nil))
			return rows, true, err
		},
		Skipped: func(err error) (string, bool) {
			var thrown vmThrownError
			if errors.As(err, &thrown) && thrown.err.Class == "TestSkip" {
				return thrown.err.Message, true
			}
			return "", false
		},
		Fault: func(err error) error { return normalizeTestError(err, topLevelLine) },
		Trace: func(err error) string {
			var clean cleanTestError
			if errors.As(err, &clean) {
				return clean.err.FramesTrace()
			}
			return ""
		},
		Isolate: vm.isolateTestPatches,
	}), nil
}

// enterFrom makes the next calls that native code makes on vm continue from caller.
func (vm *VM) enterFrom(caller *VM) (leave func()) {
	line, entryLine, pending, depth := vm.callSiteLine, vm.directEntryLine, vm.pendingTraceHost, vm.savedCallDepth()
	vm.callSiteLine, vm.directEntryLine, vm.pendingTraceHost = 0, caller.callSiteLine, caller
	vm.continueCallDepth(caller)
	// Runs that vm suspended before caller's call are not part of the next one.
	children, wrappers := vm.linkedChildren, vm.wrapperDepth.Swap(0)
	vm.linkedChildren = 0
	return func() {
		vm.linkedChildren = children
		vm.wrapperDepth.Store(wrappers)
		vm.callSiteLine, vm.directEntryLine, vm.pendingTraceHost = line, entryLine, pending
		vm.setCallDepth(depth)
	}
}

// isolateTestPatches keeps the mocks and patches of one test, on this VM and on the bridge evaluator, from reaching the next.
func (vm *VM) isolateTestPatches() func() {
	natives, methods := vm.NativeSnapshot(), runtime.SnapshotMethodPatches()
	bridge, _ := vm.statefulNative.(nativePatchController)
	var bridged map[string]native.Function
	if bridge != nil {
		bridged = bridge.NativeSnapshot()
	}
	return func() {
		vm.RestoreNatives(natives)
		runtime.RestoreMethodPatches(methods)
		if bridge != nil {
			bridge.RestoreNatives(bridged)
		}
	}
}

func (vm *VM) crossModuleParentClass(info *ClassInfo) (*Chunk, *ClassInfo, bool) {
	if info.ParentIndex >= 0 || vm.moduleLoader == nil {
		return nil, nil, false
	}
	module, className, ok := splitQualifiedClassName(info.ParentName)
	if !ok {
		return nil, nil, false
	}
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return nil, nil, false
	}
	chunk, ok := vm.moduleLoader.ModuleChunk(module)
	if !ok {
		return nil, nil, false
	}
	for i := range chunk.Classes {
		if chunk.Classes[i].Name == className {
			return chunk, &chunk.Classes[i], true
		}
	}
	return nil, nil, false
}

func methodKeysInSourceOrder(chunk Chunk, info ClassInfo) []string {
	keys := make([]string, 0, len(info.Methods))
	for key := range info.Methods {
		keys = append(keys, key)
	}
	position := func(key string) (int64, int64) {
		indices := info.Methods[key]
		if len(indices) == 0 || indices[0] < 0 || int(indices[0]) >= len(chunk.Functions) {
			return 1 << 62, 0
		}
		fn := chunk.Functions[indices[0]]
		return fn.DefLine, fn.DefColumn
	}
	sort.SliceStable(keys, func(i, j int) bool {
		li, ci := position(keys[i])
		lj, cj := position(keys[j])
		if li != lj {
			return li < lj
		}
		if ci != cj {
			return ci < cj
		}
		return keys[i] < keys[j]
	})
	return keys
}
