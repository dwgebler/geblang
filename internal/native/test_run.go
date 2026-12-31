package native

import (
	"fmt"
	"strings"
	"time"

	"geblang/internal/runtime"
)

// TestMethod is one selected @test method; Tables holds the arguments of its @cases decorators, "" for an unusable one.
type TestMethod struct {
	Name       string
	Skip       bool
	SkipReason string
	Tables     []string
	Call       func(this *runtime.Instance, args []runtime.Value, names []string) error
}

// TestDriver is what a runtime supplies for running one test class.
type TestDriver struct {
	Construct func() (*runtime.Instance, error)
	// Hook calls an optional hook, doing nothing when the class lacks it.
	Hook func(this *runtime.Instance, name string) error
	// Table calls the method that returns the rows of a @cases table; found is false when the class lacks it.
	Table func(this *runtime.Instance, name string) (rows runtime.Value, found bool, err error)
	// Skipped reports whether err came from this.skip().
	Skipped func(err error) (reason string, ok bool)
	// Fault turns err into the error whose text is reported.
	Fault func(err error) error
	// Trace is the stack trace of a reported error, or "".
	Trace func(err error) string
	// Isolate keeps mocks and patches until the returned function runs.
	Isolate func() (restore func())
}

// TestResult is the outcome of one test, or of one row of a @cases table.
type TestResult struct {
	Name    string
	Method  string
	Passed  bool
	Skipped bool
	Message string
	Trace   string
	// Assertion is true when a failed assertion, and not another error, ended the test.
	Assertion bool
	Seconds   float64
}

// TestRun is the outcome of one test class.
type TestRun struct {
	Class    string
	Total    int64
	Passed   int64
	Failed   int64
	Skipped  int64
	Failures []string
	Tests    []TestResult
}

func (r *TestRun) add(result TestResult) {
	r.Total++
	switch {
	case result.Skipped:
		r.Skipped++
	case result.Passed:
		r.Passed++
	default:
		r.Failed++
		text := result.Name + ": " + result.Message
		if result.Trace != "" {
			text += "\n" + result.Trace
		}
		r.Failures = append(r.Failures, text)
	}
	r.Tests = append(r.Tests, result)
}

// Value is the dict that test.run returns.
func (r *TestRun) Value() runtime.Value {
	failures := make([]runtime.Value, len(r.Failures))
	for i, text := range r.Failures {
		failures[i] = runtime.String{Value: text}
	}
	tests := make([]runtime.Value, len(r.Tests))
	for i, result := range r.Tests {
		entries := map[string]runtime.DictEntry{}
		putTestEntry(entries, "name", runtime.String{Value: result.Name})
		putTestEntry(entries, "passed", runtime.Bool{Value: result.Passed})
		if result.Skipped {
			putTestEntry(entries, "skipped", runtime.Bool{Value: true})
		}
		if !result.Passed {
			putTestEntry(entries, "message", runtime.String{Value: result.Message})
		}
		tests[i] = runtime.DictFromEntries(entries, nil)
	}
	entries := map[string]runtime.DictEntry{}
	putTestEntry(entries, "total", runtime.NewInt64(r.Total))
	putTestEntry(entries, "passed", runtime.NewInt64(r.Passed))
	putTestEntry(entries, "failed", runtime.NewInt64(r.Failed))
	putTestEntry(entries, "skipped", runtime.NewInt64(r.Skipped))
	putTestEntry(entries, "failures", &runtime.List{Elements: failures})
	putTestEntry(entries, "tests", &runtime.List{Elements: tests})
	return runtime.DictFromEntries(entries, nil)
}

func putTestEntry(entries map[string]runtime.DictEntry, key string, value runtime.Value) {
	name := runtime.String{Value: key}
	entries[DictKey(name)] = runtime.DictEntry{Key: name, Value: value}
}

// RunTestMethods runs a class's selected methods, each on an instance of its own so state never carries between tests.
func RunTestMethods(class string, methods []TestMethod, driver TestDriver) *TestRun {
	run := &TestRun{Class: class}
	failAll := func(prefix string, err error, trace string) {
		for _, method := range methods {
			run.add(TestResult{Name: method.Name, Method: method.Name, Message: prefix + err.Error(), Trace: trace, Assertion: failedAssertion(err)})
		}
	}
	shared, err := driver.Construct()
	if err != nil {
		failAll("", err, driver.Trace(err))
	} else if err := driver.Hook(shared, "setupClass"); err != nil {
		failAll("setupClass: ", driver.Fault(err), "")
	} else {
		for _, method := range methods {
			if method.Skip {
				run.add(TestResult{Name: method.Name, Method: method.Name, Skipped: true, Message: method.SkipReason})
				continue
			}
			if len(method.Tables) == 0 {
				run.add(driver.run(method, testRow{name: method.Name}))
				continue
			}
			rows, failure := driver.rows(shared, method)
			if failure != nil {
				run.add(*failure)
				continue
			}
			for _, row := range rows {
				run.add(driver.run(method, row))
			}
		}
	}
	if shared == nil {
		return run
	}
	if err := driver.Hook(shared, "teardownClass"); err != nil {
		run.failTeardownClass(driver.Fault(err))
	}
	return run
}

// failTeardownClass puts the failure in place of the last passing test so every format reports the same counts.
func (r *TestRun) failTeardownClass(err error) {
	failure := "teardownClass: " + err.Error()
	for i := len(r.Tests) - 1; i >= 0; i-- {
		if r.Tests[i].Passed {
			r.Passed--
			r.Failed++
			r.Failures = append(r.Failures, failure)
			r.Tests[i].Passed, r.Tests[i].Message, r.Tests[i].Assertion = false, failure, failedAssertion(err)
			return
		}
	}
	r.add(TestResult{Name: "teardownClass", Method: "teardownClass", Message: err.Error(), Assertion: failedAssertion(err)})
}

// failedAssertion reads the class that starts a thrown error's text, which both runtimes write alike.
func failedAssertion(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "AssertionError: ")
}

func (d TestDriver) run(method TestMethod, row testRow) TestResult {
	result := TestResult{Name: row.name, Method: method.Name}
	restore := d.Isolate()
	started := time.Now()
	var bodyErr, teardownErr error
	this, err := d.Construct()
	if err != nil {
		bodyErr = err
	} else {
		if bodyErr = d.Hook(this, "setup"); bodyErr == nil {
			bodyErr = row.err
			if bodyErr == nil {
				bodyErr = method.Call(this, row.args, row.names)
			}
		}
		teardownErr = d.Hook(this, "teardown")
	}
	result.Seconds = time.Since(started).Seconds()
	restore()
	if bodyErr != nil && teardownErr == nil {
		if reason, ok := d.Skipped(bodyErr); ok {
			result.Skipped, result.Message = true, reason
			return result
		}
	}
	failure := d.Fault(bodyErr)
	result.Assertion = failedAssertion(failure)
	if teardownErr != nil {
		result.Assertion = result.Assertion || (failure == nil && failedAssertion(d.Fault(teardownErr)))
		if failure != nil {
			failure = fmt.Errorf("%v; teardown: %w", failure, d.Fault(teardownErr))
		} else {
			failure = fmt.Errorf("teardown: %w", d.Fault(teardownErr))
		}
	}
	if failure == nil {
		result.Passed = true
		return result
	}
	result.Message, result.Trace = failure.Error(), d.Trace(failure)
	return result
}

// testRow is one call of a test method.
type testRow struct {
	name  string
	args  []runtime.Value
	names []string
	err   error
}

// rows reads a method's @cases table; failure is the result to report when there is nothing to run.
func (d TestDriver) rows(shared *runtime.Instance, method TestMethod) ([]testRow, *TestResult) {
	result := &TestResult{Name: method.Name, Method: method.Name}
	if len(method.Tables) > 1 || method.Tables[0] == "" {
		result.Message = `@cases takes the name of one method, such as @cases("rows")`
		return nil, result
	}
	name := method.Tables[0]
	restore := d.Isolate()
	table, found, err := d.Table(shared, name)
	restore()
	if err != nil {
		if reason, ok := d.Skipped(err); ok {
			result.Skipped, result.Message = true, reason
			return nil, result
		}
		err = d.Fault(err)
		result.Assertion = failedAssertion(err)
		err = fmt.Errorf("@cases(%q): %w", name, err)
		result.Message, result.Trace = err.Error(), d.Trace(err)
		return nil, result
	}
	if !found {
		result.Message = fmt.Sprintf("@cases(%q): the class has no method %s", name, name)
		return nil, result
	}
	var rows []testRow
	switch table := table.(type) {
	case *runtime.List:
		for i, row := range table.Items() {
			rows = append(rows, newTestRow(fmt.Sprintf("%s[%d]", method.Name, i), row))
		}
	case runtime.Dict:
		for _, key := range table.EntryKeys() {
			entry, _ := table.GetEntry(key)
			label := entry.Key.Inspect()
			if text, ok := entry.Key.(runtime.String); ok {
				label = text.Value
			}
			rows = append(rows, newTestRow(method.Name+"["+label+"]", entry.Value))
		}
	default:
		result.Message = fmt.Sprintf("@cases(%q): %s must return a list or a dict, got %s", name, name, table.TypeName())
		return nil, result
	}
	if len(rows) == 0 {
		result.Message = fmt.Sprintf("@cases(%q): %s returned no rows", name, name)
		return nil, result
	}
	return rows, nil
}

// newTestRow spreads a list over the parameters in order and a dict by name; any other value is the only argument.
func newTestRow(name string, value runtime.Value) testRow {
	row := testRow{name: name}
	switch value := value.(type) {
	case *runtime.List:
		row.args = value.Items()
	case runtime.Dict:
		for _, key := range value.EntryKeys() {
			entry, _ := value.GetEntry(key)
			parameter, ok := entry.Key.(runtime.String)
			if !ok {
				row.err = runtime.ClassifiedError{Class: "TypeError", Message: "the keys of a row must be parameter names, got " + entry.Key.Inspect()}
				return row
			}
			row.args = append(row.args, entry.Value)
			row.names = append(row.names, parameter.Value)
		}
	default:
		row.args = []runtime.Value{value}
	}
	return row
}

// TestTableName is the table a @cases decorator names: its only argument when that is a plain string.
func TestTableName(args int, first string) string {
	if args != 1 {
		return ""
	}
	return strings.TrimSpace(first)
}
