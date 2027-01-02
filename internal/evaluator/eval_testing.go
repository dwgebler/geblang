package evaluator

import (
	"errors"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"slices"
	"sort"
	"strings"
)

// SetTestReporter receives the outcome of every test.run call whose options name a report.
func (e *Evaluator) SetTestReporter(report func(name string, run *native.TestRun)) {
	e.testReporter = report
}

func (e *Evaluator) testRun(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects test class and optional options", call.Callee.String())
	}
	options, err := testRunOptionsFromArgs(call, args)
	if err != nil {
		return nil, err
	}
	run, err := e.runTestClass(call, args[0], options)
	if err != nil {
		return nil, err
	}
	if options.report != "" && e.testReporter != nil {
		e.testReporter(options.report, run)
	}
	return run.Value(), nil
}

func (e *Evaluator) runTestClass(call *ast.CallExpression, target runtime.Value, options testRunOptions) (*native.TestRun, error) {
	if bytecodeClass, ok := target.(runtime.BytecodeClass); ok {
		if e.vmDispatcher == nil {
			return nil, fmt.Errorf("%s requires VM dispatcher for bytecode class", call.Callee.String())
		}
		var tags []string
		for tag := range options.tags {
			tags = append(tags, tag)
		}
		return e.vmDispatcher.RunTestClass(call.NativeHost, bytecodeClass, tags, options.methods, options.filters)
	}
	class, ok := target.(*runtime.Class)
	if !ok {
		return nil, fmt.Errorf("%s expects a test class", call.Callee.String())
	}
	selected := filterTestMethods(class.Name, decoratedMethods(class, "test"), options)
	if len(selected) == 0 && options.filtering() {
		return &native.TestRun{Class: class.Name}, nil
	}
	methods := make([]native.TestMethod, len(selected))
	for i, method := range selected {
		methods[i] = native.TestMethod{
			Name:       method.Name,
			Skip:       hasDecorator(method.Decorators, "skip"),
			SkipReason: skipDecoratorReason(method.Decorators),
			Tables:     testTables(method.Decorators),
			Call: func(this *runtime.Instance, args []runtime.Value, names []string) error {
				if len(method.Parameters) == 0 && len(args) == 0 {
					return e.testCallError(e.applyFunctionWithThis(method, nil, this))
				}
				return e.testCallError(e.callTestRow(class.Name, method, this, args, names))
			},
		}
	}
	return native.RunTestMethods(class.Name, methods, native.TestDriver{
		Construct: func() (*runtime.Instance, error) {
			value, err := e.instantiateClass(class, nil)
			if err != nil {
				return nil, testConstructorFailure(err)
			}
			return value.(*runtime.Instance), nil
		},
		Hook: e.applyOptionalTestHook,
		Table: func(this *runtime.Instance, name string) (runtime.Value, bool, error) {
			method, ok := lookupMethod(this.Class, name)
			if !ok {
				if method, ok = lookupStaticMethod(this.Class, name); !ok {
					return nil, false, nil
				}
				this = nil
			}
			rows, err := runtime.SettleTasks(e.applyFunctionWithThis(method, nil, this))
			if err != nil {
				return nil, true, e.testCallError(nil, err)
			}
			return rows, true, nil
		},
		Skipped: func(err error) (string, bool) {
			thrown := runtime.NewRecoverableError(err)
			return thrown.Message, thrown.Class == "TestSkip"
		},
		Fault: func(err error) error { return err },
		Trace: func(err error) string {
			var thrown thrownError
			if errors.As(err, &thrown) {
				return thrown.value.FramesTrace()
			}
			return ""
		},
		Isolate: e.isolateTestPatches,
	}), nil
}

// isolateTestPatches keeps the mocks and patches of one test from reaching the next.
func (e *Evaluator) isolateTestPatches() func() {
	natives, methods := e.natives.Snapshot(), runtime.SnapshotMethodPatches()
	var vmNatives map[string]native.Function
	if e.vmDispatcher != nil {
		vmNatives = e.vmDispatcher.NativeSnapshot()
	}
	return func() {
		e.natives.Restore(natives)
		runtime.RestoreMethodPatches(methods)
		if e.vmDispatcher != nil {
			e.vmDispatcher.RestoreNatives(vmNatives)
		}
	}
}

var testRowCall = &ast.CallExpression{Arguments: []ast.CallArgument{{Value: &ast.Identifier{Value: "row"}, Spread: true}}}

// callTestRow calls a test method with a table row, bound as a spread argument would be.
func (e *Evaluator) callTestRow(class string, method runtime.Function, this *runtime.Instance, args []runtime.Value, names []string) (runtime.Value, error) {
	var row runtime.Value = &runtime.List{Elements: args}
	if len(names) > 0 {
		entries := map[string]runtime.DictEntry{}
		for i, name := range names {
			// A spread argument may hold names the method lacks; in a row they are a mistake.
			if !slices.ContainsFunc(method.Parameters, func(p ast.Parameter) bool { return strings.EqualFold(p.Name.Value, name) }) {
				return nil, thrownError{value: e.withTrace(runtime.NewRecoverableError(fmt.Errorf("no matching overload for %s.%s", class, method.Name)))}
			}
			putDict(entries, name, args[i])
		}
		row = runtime.DictFromEntries(entries, nil)
	}
	env := runtime.NewEnvironment()
	if err := env.Define("row", row, true); err != nil {
		return nil, err
	}
	value, err := e.applyOverloadedMethod(class+"."+method.Name, []runtime.Function{method}, nil, testRowCall, env, this, nil)
	var thrown thrownError
	if _, exit := asExitError(err); err != nil && !exit && !errors.As(err, &thrown) {
		return nil, thrownError{value: e.withTrace(runtime.NewRecoverableError(err))}
	}
	return value, err
}

func testTables(decorators []ast.Decorator) []string {
	var tables []string
	for _, d := range decorators {
		if !strings.EqualFold(d.Name.Value, "cases") {
			continue
		}
		name := ""
		if len(d.Arguments) > 0 {
			if literal, ok := d.Arguments[0].Value.(*ast.StringLiteral); ok {
				name = literal.Value
			}
		}
		tables = append(tables, native.TestTableName(len(d.Arguments), name))
	}
	return tables
}

// testConstructorFailure is the failure every affected test reports when a test class cannot be constructed, or nil.
func testConstructorFailure(err error) error {
	if err == nil {
		return nil
	}
	if exit := runtime.TestConstructorExit(err); exit != nil {
		return exit
	}
	return fmt.Errorf("constructor: %w", err)
}

// skipDecoratorReason returns the optional string argument of a @Skip decorator.
func skipDecoratorReason(decorators []ast.Decorator) string {
	for _, d := range decorators {
		if !strings.EqualFold(d.Name.Value, "skip") || len(d.Arguments) == 0 {
			continue
		}
		if lit, ok := d.Arguments[0].Value.(*ast.StringLiteral); ok {
			return lit.Value
		}
	}
	return ""
}

// testMock(moduleName, {"fname": callable, ...}) installs patches
// on the registry shared by all native calls so subsequent
// invocations of those module functions dispatch to the user's
// callable instead. Patches roll back automatically at the end
// of each @test method via the snapshot/restore in testRun.
func (e *Evaluator) testMock(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects (moduleName, dict<string, callable>)", call.Callee.String())
	}
	moduleName, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s moduleName must be a string", call.Callee.String())
	}
	replacements, ok := args[1].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("%s second argument must be a dict<string, callable>", call.Callee.String())
	}
	for _, __dk := range replacements.EntryKeys() {
		entry, _ := replacements.GetEntry(__dk)
		fnameValue, ok := entry.Key.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s dict keys must be strings", call.Callee.String())
		}
		fname := fnameValue.Value
		e.ensureBuiltinFunctions()
		if _, builtin := e.builtins[moduleName.Value][fname]; !builtin && !e.natives.Has(moduleName.Value, fname) {
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s: %s.%s is not a native function that can be mocked", call.Callee.String(), moduleName.Value, fname)}
		}
		if policy := native.ActiveRestriction(); policy != nil {
			if err := policy.CheckMember(moduleName.Value, fname); err != nil {
				return nil, err
			}
		}
		callable := entry.Value
		patch := e.makeMockPatch(call, callable)
		e.natives.Patch(moduleName.Value, fname, patch)
		/* When running with the bytecode VM as the primary engine,
		 * the VM has its own registry; mirror the patch there so
		 * test.mock works on either dispatch path. */
		if e.vmDispatcher != nil {
			e.vmDispatcher.PatchNative(moduleName.Value, fname, patch)
		}
	}
	return runtime.Null{}, nil
}

// testRestore(module, fname) removes a single patch.
func (e *Evaluator) testRestore(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects (moduleName, fname) or (classOrObject, methodName)", call.Callee.String())
	}
	if _, isModule := args[0].(runtime.String); !isModule {
		return e.testRestorePatch(call, args)
	}
	moduleName, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s moduleName must be a string", call.Callee.String())
	}
	fname, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s fname must be a string", call.Callee.String())
	}
	e.natives.Unpatch(moduleName.Value, fname.Value)
	if e.vmDispatcher != nil {
		e.vmDispatcher.UnpatchNative(moduleName.Value, fname.Value)
	}
	return runtime.Null{}, nil
}

// testRestoreAll() clears every active patch. The test runner
// also calls this implicitly between methods.
func (e *Evaluator) testRestoreAll(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("%s expects no arguments", call.Callee.String())
	}
	e.natives.Restore(nil)
	if e.vmDispatcher != nil {
		e.vmDispatcher.RestoreNatives(nil)
	}
	runtime.RestoreMethodPatches(runtime.MethodPatchSnapshot{})
	return runtime.Null{}, nil
}

// makeMockPatch wraps a Geblang callable as a native.Function so
// the registry can dispatch native-call sites through it. The
// callable runs back through the evaluator via applyCallableValue.
func (e *Evaluator) makeMockPatch(call *ast.CallExpression, callable runtime.Value) native.Function {
	return func(args []runtime.Value) (runtime.Value, error) {
		return e.invokeMockCallable(call, callable, args)
	}
}

func (e *Evaluator) invokeMockCallable(call *ast.CallExpression, callable runtime.Value, args []runtime.Value) (runtime.Value, error) {
	switch fn := callable.(type) {
	case runtime.Function:
		return e.applyFunction(fn, args)
	case runtime.OverloadedFunction:
		for _, overload := range fn.Overloads {
			if len(overload.Parameters) == len(args) {
				return e.applyFunction(overload, args)
			}
		}
		return nil, fmt.Errorf("test.mock: no matching overload for %d arguments", len(args))
	}
	return nil, fmt.Errorf("test.mock: replacement is not callable")
}

type testRunOptions struct {
	tags    map[string]bool
	methods []string
	filters []string
	// report names this run for the reporter; only the geblang test runner sets it.
	report string
}

func (o testRunOptions) filtering() bool {
	return len(o.tags) > 0 || len(o.methods) > 0 || len(o.filters) > 0
}

func testRunOptionsFromArgs(call *ast.CallExpression, args []runtime.Value) (testRunOptions, error) {
	options := testRunOptions{}
	if len(args) == 1 {
		return options, nil
	}
	dict, ok := args[1].(runtime.Dict)
	if !ok {
		return options, fmt.Errorf("%s options must be dict", call.Callee.String())
	}
	if value, ok := dictField(dict, "report"); ok {
		if name, ok := value.(runtime.String); ok {
			options.report = name.Value
		}
	}
	if value, ok := dictField(dict, "tags"); ok {
		list, ok := value.(*runtime.List)
		if !ok {
			return options, fmt.Errorf("%s options.tags must be list<string>", call.Callee.String())
		}
		options.tags = map[string]bool{}
		for _, element := range list.Elements {
			tag, ok := element.(runtime.String)
			if !ok {
				return options, fmt.Errorf("%s options.tags must be list<string>", call.Callee.String())
			}
			options.tags[strings.ToLower(tag.Value)] = true
		}
	}
	for _, key := range []string{"methods", "filter"} {
		value, ok := dictField(dict, key)
		if !ok {
			continue
		}
		patterns, err := testPatternList(call, key, value)
		if err != nil {
			return options, err
		}
		if key == "methods" {
			options.methods = patterns
		} else {
			options.filters = patterns
		}
	}
	return options, nil
}

func testPatternList(call *ast.CallExpression, key string, value runtime.Value) ([]string, error) {
	list, ok := value.(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s options.%s must be list<string>", call.Callee.String(), key)
	}
	patterns := make([]string, 0, len(list.Elements))
	for _, element := range list.Elements {
		pattern, ok := element.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s options.%s must be list<string>", call.Callee.String(), key)
		}
		if err := native.ValidateTestPattern(pattern.Value); err != nil {
			return nil, fmt.Errorf("%s options.%s: %v", call.Callee.String(), key, err)
		}
		patterns = append(patterns, pattern.Value)
	}
	return patterns, nil
}

func filterTestMethods(className string, methods []runtime.Function, options testRunOptions) []runtime.Function {
	if !options.filtering() {
		return methods
	}
	filtered := []runtime.Function{}
	for _, method := range methods {
		if !native.TestMethodSelected(options.methods, options.filters, className, method.Name) {
			continue
		}
		if len(options.tags) == 0 {
			filtered = append(filtered, method)
			continue
		}
		for _, tag := range testMethodTags(method) {
			if options.tags[strings.ToLower(tag)] {
				filtered = append(filtered, method)
				break
			}
		}
	}
	return filtered
}

func testMethodTags(method runtime.Function) []string {
	tags := []string{}
	for _, decorator := range method.Decorators {
		if !strings.EqualFold(decorator.Name.Value, "tag") {
			continue
		}
		for _, arg := range decorator.Arguments {
			if literal, ok := arg.Value.(*ast.StringLiteral); ok {
				tags = append(tags, literal.Value)
			}
		}
	}
	return tags
}

func (e *Evaluator) applyOptionalTestHook(instance *runtime.Instance, name string) error {
	if instance == nil {
		return nil
	}
	method, ok := lookupMethod(instance.Class, name)
	if !ok {
		return nil
	}
	return e.testCallError(e.applyFunctionWithThis(method, nil, instance))
}

// testCallError waits for a task the test or hook returned, and turns a sys.exit into a failure as the VM runner does.
func (e *Evaluator) testCallError(value runtime.Value, err error) error {
	_, err = runtime.SettleTasks(value, err)
	if exit, ok := asExitError(err); ok {
		return runtime.TestExitError{Code: exit.code}
	}
	var thrown thrownError
	if errors.As(err, &thrown) {
		return thrownError{value: e.withConsumerFrames(err, thrown.value)}
	}
	return err
}

func decoratedMethods(class *runtime.Class, decorator string) []runtime.Function {
	methods := []runtime.Function{}
	seen := map[string]bool{}
	for current := class; current != nil; current = current.Parent {
		own := []runtime.Function{}
		for key, overloads := range current.Methods {
			if seen[key] {
				continue
			}
			for _, method := range overloads {
				if !hasDecorator(method.Decorators, decorator) {
					continue
				}
				seen[key] = true
				own = append(own, method)
			}
		}
		sort.SliceStable(own, func(i, j int) bool { return methodSourceBefore(own[i], own[j]) })
		methods = append(methods, own...)
	}
	return methods
}

func methodSourceBefore(a, b runtime.Function) bool {
	if a.Body == nil || b.Body == nil {
		return a.Name < b.Name
	}
	if a.Body.Token.Line != b.Body.Token.Line {
		return a.Body.Token.Line < b.Body.Token.Line
	}
	return a.Body.Token.Column < b.Body.Token.Column
}

func hasDecorator(decorators []ast.Decorator, name string) bool {
	for _, decorator := range decorators {
		if strings.EqualFold(decorator.Name.Value, name) {
			return true
		}
	}
	return false
}

func (e *Evaluator) nativeTestAssertion(name string) func(*runtime.Instance, []runtime.Value) (runtime.Value, error) {
	return func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if strings.EqualFold(name, "assertThrows") {
			return runtime.WithAssertionMessage(name, args, 2, e.assertThrowsImpl)
		}
		if strings.EqualFold(name, "assertThrowsOf") {
			return runtime.WithAssertionMessage(name, args, 3, e.assertThrowsOfImpl)
		}
		value, handled, err := runtime.RunTestAssertion(name, args)
		if !handled {
			return nil, fmt.Errorf("unknown test assertion %s", name)
		}
		return value, err
	}
}

// assertThrowsOfImpl asserts the callable raises an error whose class
// matches `expectedClass` (walking the parent chain like a catch
// clause). The class argument is either a class value or a string
// class name; the latter lets built-in error classes
// (RuntimeError, PermissionError, ...) be referenced without
// requiring them to be reified as runtime values. Optional third
// argument is a substring that must appear in the error message.
func (e *Evaluator) assertThrowsOfImpl(args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, fmt.Errorf("Test.assertThrowsOf expects (callable, classOrName[, expectedSubstring[, message]])")
	}
	if !runtime.IsCallableValue(args[0]) && !runtime.IsClassValue(args[0]) {
		return nil, fmt.Errorf("Test.assertThrowsOf expects a callable as the first argument")
	}
	expectedClass, err := classNameFromValue(args[1])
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
	_, err = e.invokeAssertedCallable(args[0])
	if isExitError(err) {
		return nil, err
	}
	if err == nil {
		return nil, runtime.AssertionFailure("expected callable to throw %s, but it returned normally", expectedClass)
	}
	if !runtime.ErrorIsClassValue(runtime.ThrownErrorValue(err), args[1]) {
		return nil, runtime.AssertionFailure("expected %s, got %s", expectedClass, err.Error())
	}
	if expectedSub != "" && !strings.Contains(err.Error(), expectedSub) {
		return nil, runtime.AssertionFailure("expected error containing %q, got %q", expectedSub, err.Error())
	}
	return runtime.Null{}, nil
}

// classNameFromValue projects a class reference into its name.
// Accepts a string (for built-in error classes whose identifiers
// aren't reified as values) or a runtime class value (user-
// defined classes referenced by name in source).
func classNameFromValue(v runtime.Value) (string, error) {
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

// invokeAssertedCallable calls a function directly and any other callable, such as a class, as a zero-argument call expression.
func (e *Evaluator) invokeAssertedCallable(callable runtime.Value) (runtime.Value, error) {
	if fn, ok := callable.(runtime.Function); ok {
		return runtime.SettleTasks(e.applyFunction(fn, nil))
	}
	call := &ast.CallExpression{Callee: &ast.Identifier{Value: "callable"}}
	return runtime.SettleTasks(e.applyCallableValue(callable, call, runtime.NewEnvironment(), nil))
}

// assertThrowsImpl invokes the callable arg and asserts it raises.
// Signature: assertThrows(callable) or assertThrows(callable, expectedSubstring).
func (e *Evaluator) assertThrowsImpl(args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("Test.assertThrows expects (callable[, expectedSubstring[, message]])")
	}
	if !runtime.IsCallableValue(args[0]) && !runtime.IsClassValue(args[0]) {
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
	_, err := e.invokeAssertedCallable(args[0])
	if isExitError(err) {
		return nil, err
	}
	if err == nil {
		return nil, runtime.AssertionFailure("expected callable to throw, but it returned normally")
	}
	if expectedSub != "" && !strings.Contains(err.Error(), expectedSub) {
		return nil, runtime.AssertionFailure("expected error containing %q, got %q", expectedSub, err.Error())
	}
	return runtime.Null{}, nil
}

// withTestPatches routes every builtin module function through the test.mock patch table first.
func withTestPatches(modules map[string]map[string]builtinFunc) map[string]map[string]builtinFunc {
	for module, functions := range modules {
		for name, fn := range functions {
			key, inner := native.Key(module, name), fn
			functions[name] = func(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
				if patch := native.LookupPatch(key); patch != nil {
					return patch(args)
				}
				result, err := inner(call, args)
				var handleErr native.HandleTypeError
				if err != nil && errors.As(err, &handleErr) {
					if handleErr.Callee == "" {
						handleErr.Callee = key
					}
					return result, handleErr
				}
				return result, err
			}
		}
	}
	return modules
}
