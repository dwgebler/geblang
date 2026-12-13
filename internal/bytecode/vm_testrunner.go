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
		if fault.TopLevelLine == 0 {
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

// testFailureWithTrace mirrors the evaluator's failureWithTrace: clean message plus the thrown error's full frame trace.
func testFailureWithTrace(err error) string {
	msg := err.Error()
	var clean cleanTestError
	if errors.As(err, &clean) {
		if t := clean.err.FramesTrace(); t != "" {
			return msg + "\n" + t
		}
	}
	return msg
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
		return nil, fmt.Errorf("Test.assertThrowsOf expects (callable, classOrName[, expectedSubstring])")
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
	actualClass := extractThrownErrorClass(err)
	text := thrownErrorText(err)
	if !vm.thrownErrorMatchesClass(err, actualClass, expectedClass) {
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

func extractThrownErrorClass(err error) string {
	var typed runtime.TypedError
	if errors.As(err, &typed) {
		return typed.ErrorClass()
	}
	return runtime.RecoverableErrorClass(err)
}

// errorTypeMatchesClass mirrors the evaluator's errorTypeMatches
// but walks the chunk's class table for user-defined error
// hierarchies plus the built-in error chain for system classes.
func (vm *VM) errorTypeMatchesClass(actual, target string) bool {
	if target == "" || target == "Error" {
		// FatalError is its own tier, not an Error.
		return actual != "FatalError"
	}
	if actual == target {
		return true
	}
	for current := actual; current != ""; {
		if current == target {
			return true
		}
		next, ok := vm.lookupErrorParent(current)
		if !ok {
			break
		}
		current = next
	}
	return false
}

// thrownErrorMatchesClass also consults the thrown error's parent chain, which covers classes declared in other modules.
func (vm *VM) thrownErrorMatchesClass(err error, actual, target string) bool {
	if vm.errorTypeMatchesClass(actual, target) {
		return true
	}
	if thrown, ok := boundaryFaultToError(err); ok {
		for _, parent := range thrown.Parents {
			if parent == target || parent[strings.LastIndexByte(parent, '.')+1:] == target {
				return true
			}
		}
	}
	return false
}

func (vm *VM) lookupErrorParent(class string) (string, bool) {
	for _, c := range vm.chunk.Classes {
		if c.Name == class {
			if c.ParentName != "" {
				return c.ParentName, true
			}
			break
		}
	}
	if parent := runtime.BuiltinErrorParent(class); parent != "" {
		return parent, true
	}
	return "", false
}

// assertThrowsImpl mirrors the evaluator's assertThrows so VM-mode
// tests can use the same helper. Signature:
// assertThrows(callable) or assertThrows(callable, expectedSubstring).
// invokeAssertedCallable calls a class the way a call expression does, constructing it; other callables go through callCallable.
func (vm *VM) invokeAssertedCallable(callable runtime.Value) (runtime.Value, error) {
	if !runtime.IsClassValue(callable) {
		return vm.callCallable(callable, nil)
	}
	constants, wrapper := invokeWrapper(callable, nil)
	return vm.runWrapperWithRawCall(constants, wrapper, -1, false, nil, nil, traceLink{})
}

func (vm *VM) assertThrowsImpl(args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("Test.assertThrows expects (callable[, expectedSubstring])")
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

// CallInstanceMethod calls a named method on instance via the VM.
func (vm *VM) CallInstanceMethod(instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, error) {
	return vm.CallMethod(instance, name, args)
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

func emptyTestRunResult() runtime.Value {
	entries := map[string]runtime.DictEntry{}
	for _, key := range []string{"total", "passed", "failed", "skipped"} {
		k := runtime.String{Value: key}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.NewInt64(0)}
	}
	for _, key := range []string{"failures", "tests"} {
		k := runtime.String{Value: key}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: &runtime.List{}}
	}
	return runtime.DictFromEntries(entries, nil)
}

// RunTestClass runs all @test-decorated methods on a bytecode class and returns a result dict.
func (vm *VM) RunTestClass(class runtime.BytecodeClass, tagFilter []string, methodFilter []string, nameFilter []string) (runtime.Value, error) {
	if class.Module != vm.moduleName && vm.moduleLoader != nil {
		return vm.moduleLoader.RunModuleTestClass(class, tagFilter, methodFilter, nameFilter, vm)
	}
	return vm.RunTestClassAt(class.Index, tagFilter, methodFilter, nameFilter)
}

func (vm *VM) RunTestClassAt(classIndex int64, tagFilter []string, methodFilter []string, nameFilter []string) (runtime.Value, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	classInfo := vm.chunk.Classes[classIndex]

	// The runner is entered from the test.run native, whose call-site line is the top-level frame's line for every failure trace it produces.
	topLevelLine := vm.nativeCallLine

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
			for _, dec := range decs {
				if strings.EqualFold(dec.Name, "skip") {
					skip = true
					if len(dec.Args) > 0 {
						if s, ok := dec.Args[0].(runtime.String); ok {
							skipReason = s.Value
						}
					}
				}
			}
			testMethods = append(testMethods, testMethod{callKey: methodKey, displayName: displayName, skip: skip, skipReason: skipReason})
		}
		if info.ParentIndex >= 0 && int(info.ParentIndex) < len(chunk.Classes) {
			collectMethods(chunk, chunk.Classes[info.ParentIndex])
		} else if parentChunk, parentInfo, ok := vm.crossModuleParentClass(&info); ok {
			collectMethods(*parentChunk, *parentInfo)
		}
	}
	collectMethods(vm.chunk, classInfo)
	if len(testMethods) == 0 && (len(tagFilter) > 0 || len(methodFilter) > 0 || len(nameFilter) > 0) {
		return emptyTestRunResult(), nil
	}

	instanceValue, err := vm.ConstructClass(classIndex, nil)
	instance, ok := instanceValue.(*runtime.Instance)
	if err == nil && !ok {
		err = fmt.Errorf("ConstructClass did not return an instance")
	}
	constructFailure := testConstructorFailure(err, topLevelLine)

	hasMethod := func(name string) bool {
		return instance != nil && vm.HasInstanceMethod(instance, name)
	}
	// Enter test methods directly on this VM (not a runWrapper callVM) so they observe normal top-level state: async functions used as values wrap in a Task (the wrapper VM forces syncMode), and test.mock patches on this VM's registry are visible to the body.
	callHook := func(target *runtime.Instance, name string) error {
		vm.directEntryLine, vm.callSiteLine = topLevelLine, topLevelLine
		_, err := vm.CallMethodFast(target, name, nil)
		vm.directEntryLine, vm.callSiteLine = 0, 0
		return err
	}
	bridge, _ := vm.statefulNative.(nativePatchController)
	// snapshotPatches captures the test.mock overlay on both the VM registry and the bridge evaluator so a method's mocks roll back before the next, matching the evaluator runner.
	snapshotPatches := func() func() {
		vmSnap := vm.NativeSnapshot()
		methodPatches := runtime.SnapshotMethodPatches()
		var bridgeSnap map[string]native.Function
		if bridge != nil {
			bridgeSnap = bridge.NativeSnapshot()
		}
		return func() {
			vm.RestoreNatives(vmSnap)
			runtime.RestoreMethodPatches(methodPatches)
			if bridge != nil {
				bridge.RestoreNatives(bridgeSnap)
			}
		}
	}

	total := int64(0)
	passed := int64(0)
	failed := int64(0)
	skipped := int64(0)
	failures := []runtime.Value{}
	tests := []runtime.Value{}
	lastPassed, lastPassedName := -1, ""

	buildTestEntry := func(name string, ok bool, message string) runtime.Value {
		entries := map[string]runtime.DictEntry{}
		k := runtime.String{Value: "name"}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.String{Value: name}}
		k = runtime.String{Value: "passed"}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.Bool{Value: ok}}
		if !ok {
			k = runtime.String{Value: "message"}
			entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.String{Value: message}}
		}
		return runtime.DictFromEntries(entries, nil)
	}

	buildSkippedEntry := func(name string, reason string) runtime.Value {
		entries := map[string]runtime.DictEntry{}
		k := runtime.String{Value: "name"}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.String{Value: name}}
		k = runtime.String{Value: "passed"}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.Bool{Value: false}}
		k = runtime.String{Value: "skipped"}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.Bool{Value: true}}
		k = runtime.String{Value: "message"}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.String{Value: reason}}
		return runtime.DictFromEntries(entries, nil)
	}

	setupFailed := false
	if constructFailure != nil {
		setupFailed = true
		failed = int64(len(testMethods))
		for _, m := range testMethods {
			total++
			failures = append(failures, runtime.String{Value: m.displayName + ": " + testFailureWithTrace(constructFailure)})
			tests = append(tests, buildTestEntry(m.displayName, false, constructFailure.Error()))
		}
	} else if hasMethod("setupClass") {
		if err := callHook(instance, "setupClass"); err != nil {
			err = normalizeTestError(err, topLevelLine)
			setupFailed = true
			failed = int64(len(testMethods))
			for _, m := range testMethods {
				total++
				failures = append(failures, runtime.String{Value: m.displayName + ": setupClass: " + err.Error()})
				tests = append(tests, buildTestEntry(m.displayName, false, "setupClass: "+err.Error()))
			}
		}
	}

	if !setupFailed {
		for _, m := range testMethods {
			total++
			if m.skip {
				skipped++
				tests = append(tests, buildSkippedEntry(m.displayName, m.skipReason))
				continue
			}
			restorePatches := snapshotPatches()
			var bodyErr, teardownErr error
			// Each test runs on its own instance so state never carries between tests.
			testValue, constructErr := vm.ConstructClass(classIndex, nil)
			testInstance, isInstance := testValue.(*runtime.Instance)
			if constructErr != nil || !isInstance {
				if constructErr == nil {
					constructErr = fmt.Errorf("ConstructClass did not return an instance")
				}
				bodyErr = testConstructorFailure(constructErr, topLevelLine)
			} else {
				if hasMethod("setup") {
					bodyErr = callHook(testInstance, "setup")
				}
				if bodyErr == nil {
					bodyErr = callHook(testInstance, m.callKey)
				}
				if hasMethod("teardown") {
					teardownErr = callHook(testInstance, "teardown")
				}
			}
			restorePatches()
			if bodyErr != nil && teardownErr == nil {
				var thrown vmThrownError
				if errors.As(bodyErr, &thrown) && thrown.err.Class == "TestSkip" {
					skipped++
					tests = append(tests, buildSkippedEntry(m.displayName, thrown.err.Message))
					continue
				}
			}
			bodyErr = normalizeTestError(bodyErr, topLevelLine)
			teardownErr = normalizeTestError(teardownErr, topLevelLine)
			testErr := bodyErr
			if teardownErr != nil {
				if testErr != nil {
					testErr = fmt.Errorf("%v; teardown: %w", testErr, teardownErr)
				} else {
					testErr = fmt.Errorf("teardown: %w", teardownErr)
				}
			}
			if testErr != nil {
				failed++
				failures = append(failures, runtime.String{Value: m.displayName + ": " + testFailureWithTrace(testErr)})
				tests = append(tests, buildTestEntry(m.displayName, false, testErr.Error()))
			} else {
				passed++
				lastPassed, lastPassedName = len(tests), m.displayName
				tests = append(tests, buildTestEntry(m.displayName, true, ""))
			}
		}
	}

	if hasMethod("teardownClass") {
		if err := callHook(instance, "teardownClass"); err != nil {
			err = normalizeTestError(err, topLevelLine)
			failed++
			failures = append(failures, runtime.String{Value: "teardownClass: " + err.Error()})
			// The failure takes the place of the last passing test so every format reports the same counts.
			if lastPassed >= 0 {
				passed--
				tests[lastPassed] = buildTestEntry(lastPassedName, false, "teardownClass: "+err.Error())
			} else {
				total++
				tests = append(tests, buildTestEntry("teardownClass", false, err.Error()))
			}
		}
	}

	setEntry := func(entries map[string]runtime.DictEntry, key string, val runtime.Value) {
		k := runtime.String{Value: key}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: val}
	}
	entries := map[string]runtime.DictEntry{}
	setEntry(entries, "total", runtime.NewInt64(total))
	setEntry(entries, "passed", runtime.NewInt64(passed))
	setEntry(entries, "failed", runtime.NewInt64(failed))
	setEntry(entries, "skipped", runtime.NewInt64(skipped))
	setEntry(entries, "failures", &runtime.List{Elements: failures})
	setEntry(entries, "tests", &runtime.List{Elements: tests})
	return runtime.DictFromEntries(entries, nil), nil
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
