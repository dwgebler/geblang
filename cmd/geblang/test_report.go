package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"

	"geblang/internal/native"
)

// testOutput holds what a test file prints; a task that a test left running may still write to it.
type testOutput struct {
	mu   sync.Mutex
	text strings.Builder
}

func (o *testOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(p)
}

func (o *testOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

// testFileReport collects the outcome of each class of one test file and prints it after the class's own output.
type testFileReport struct {
	format  string
	out     *testOutput
	stdout  io.Writer
	classes []*native.TestRun
}

func newTestFileReport(format string, out *testOutput, stdout io.Writer) *testFileReport {
	return &testFileReport{format: format, out: out, stdout: stdout}
}

func (r *testFileReport) add(name string, run *native.TestRun) {
	run.Class = name
	r.classes = append(r.classes, run)
	var b bytes.Buffer
	switch r.format {
	case "teamcity":
		writeTeamcityClass(&b, run)
	case "verbose":
		fmt.Fprintln(&b, name)
		for _, test := range run.Tests {
			switch {
			case test.Skipped:
				fmt.Fprintf(&b, "  SKIP %s: %s\n", test.Name, test.Message)
			case test.Passed:
				fmt.Fprintf(&b, "  PASS %s\n", test.Name)
			default:
				fmt.Fprintf(&b, "  FAIL %s: %s\n", test.Name, test.Message)
			}
		}
	default:
		for _, failure := range run.Failures {
			fmt.Fprintf(&b, "FAIL %s: %s\n", name, failure)
		}
	}
	if b.Len() == 0 {
		return
	}
	r.endLine()
	_, _ = r.stdout.Write(b.Bytes())
}

// endLine keeps the runner's own lines apart from text a test printed without a final newline.
func (r *testFileReport) endLine() {
	if text := r.out.String(); text != "" && !strings.HasSuffix(text, "\n") {
		_, _ = r.stdout.Write([]byte("\n"))
	}
}

func (r *testFileReport) print() {
	r.endLine()
	fmt.Print(r.out.String())
}

func (r *testFileReport) result() testFileResult {
	result := testFileResult{Classes: r.classes}
	for _, run := range r.classes {
		result.Total += run.Total
		result.Failed += run.Failed
		result.Skipped += run.Skipped
	}
	return result
}

func writeTeamcityClass(w io.Writer, run *native.TestRun) {
	class := teamcityEscape(run.Class)
	fmt.Fprintf(w, "##teamcity[testSuiteStarted name='%s' locationHint='geblang_test://%s']\n", class, class)
	for _, test := range run.Tests {
		name := teamcityEscape(test.Name)
		fmt.Fprintf(w, "##teamcity[testStarted name='%s' locationHint='geblang_test://%s/%s' captureStandardOutput='true']\n", name, class, teamcityEscape(test.Method))
		if test.Skipped {
			fmt.Fprintf(w, "##teamcity[testIgnored name='%s' message='%s']\n", name, teamcityEscape(test.Message))
		} else if !test.Passed {
			fmt.Fprintf(w, "##teamcity[testFailed name='%s' message='%s']\n", name, teamcityEscape(test.Message))
		}
		fmt.Fprintf(w, "##teamcity[testFinished name='%s']\n", name)
	}
	fmt.Fprintf(w, "##teamcity[testSuiteFinished name='%s']\n", class)
}

// buildTestRunner is the code appended to a test file: one reported test.run call for each class.
func buildTestRunner(classes []string, sel testSelection) string {
	var b strings.Builder
	b.WriteString("import test as __geb_test;\n")
	for _, class := range classes {
		fmt.Fprintf(&b, "__geb_test.run(%s, {\"tags\": %s, \"methods\": %s, \"filter\": %s, \"report\": %q});\n",
			class, geblangStringList(sel.tags), geblangStringList(sel.methods), geblangStringList(sel.filters), class)
	}
	return b.String()
}
