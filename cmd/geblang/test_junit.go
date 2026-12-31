package main

import (
	"encoding/xml"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"geblang/internal/native"
)

type junitSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Tests    int64        `xml:"tests,attr"`
	Failures int64        `xml:"failures,attr"`
	Errors   int64        `xml:"errors,attr"`
	Skipped  int64        `xml:"skipped,attr"`
	Time     string       `xml:"time,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	order    int
	Name     string      `xml:"name,attr"`
	File     string      `xml:"file,attr"`
	Tests    int64       `xml:"tests,attr"`
	Failures int64       `xml:"failures,attr"`
	Errors   int64       `xml:"errors,attr"`
	Skipped  int64       `xml:"skipped,attr"`
	Time     string      `xml:"time,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	ClassName string        `xml:"classname,attr"`
	File      string        `xml:"file,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitProblem `xml:"failure"`
	Error     *junitProblem `xml:"error"`
	Skipped   *junitProblem `xml:"skipped"`
}

type junitProblem struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr,omitempty"`
	Text    string `xml:",chardata"`
}

// junitReport gathers the results of a run for --junit; its methods do nothing on nil.
type junitReport struct {
	path string
	dir  string
	// order is where each file comes in the run; parallel files finish in any order.
	order   map[string]int
	running map[string]bool
	mu      sync.Mutex
	seconds float64
	suites  junitSuites
}

func newJUnitReport(path string) (*junitReport, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(full); err == nil && info.IsDir() {
		return nil, fmt.Errorf("%s is a directory", path)
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return nil, err
	}
	dir, err := os.Getwd()
	return &junitReport{path: full, dir: dir, order: map[string]int{}, running: map[string]bool{}}, err
}

func (r *junitReport) expect(files []string) {
	if r != nil {
		for i, file := range files {
			r.order[file] = i
		}
	}
}

func (r *junitReport) start(file string) {
	if r != nil {
		r.mu.Lock()
		r.running[file] = true
		r.mu.Unlock()
	}
}

// stopped writes the results so far when a resource limit ends the run.
func (r *junitReport) stopped() {
	if r == nil {
		return
	}
	r.mu.Lock()
	files := slices.Collect(maps.Keys(r.running))
	r.mu.Unlock()
	if len(files) == 0 {
		files = []string{"geblang test"}
	}
	for _, file := range files {
		r.add(file, testFileResult{Error: "a resource limit stopped the run"})
	}
	_ = r.write()
}

func (r *junitReport) add(file string, result testFileResult) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.running, file)
	order, ok := r.order[file]
	if !ok {
		order = len(r.order)
	}
	prefix := strings.ReplaceAll(strings.Trim(filepath.ToSlash(strings.TrimSuffix(r.relative(file), ".gb")), "./"), "/", ".")
	for _, run := range result.Classes {
		suite := junitSuite{order: order, Name: run.Class, File: filepath.ToSlash(file)}
		seconds := 0.0
		for _, test := range run.Tests {
			suite.add(junitTestCase(test, prefix+"."+run.Class, suite.File))
			seconds += test.Seconds
		}
		r.addSuite(suite, seconds)
	}
	if result.Error != "" {
		summary, _, _ := strings.Cut(result.Error, "\n")
		suite := junitSuite{order: order, Name: filepath.ToSlash(file), File: filepath.ToSlash(file)}
		suite.add(junitCase{Name: filepath.Base(file), ClassName: prefix, File: suite.File, Time: junitTime(0), Error: &junitProblem{Message: summary, Text: result.Error}})
		r.addSuite(suite, 0)
	}
}

// relative is the path from where the run started, or the given one for a file elsewhere.
func (r *junitReport) relative(file string) string {
	if !filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	if inside, err := filepath.Rel(r.dir, file); err == nil && !strings.HasPrefix(inside, "..") {
		return inside
	}
	return file
}

func (r *junitReport) addSuite(suite junitSuite, seconds float64) {
	suite.Time = junitTime(seconds)
	r.seconds += seconds
	r.suites.Tests += suite.Tests
	r.suites.Failures += suite.Failures
	r.suites.Errors += suite.Errors
	r.suites.Skipped += suite.Skipped
	r.suites.Suites = append(r.suites.Suites, suite)
}

func (s *junitSuite) add(test junitCase) {
	s.Tests++
	switch {
	case test.Failure != nil:
		s.Failures++
	case test.Error != nil:
		s.Errors++
	case test.Skipped != nil:
		s.Skipped++
	}
	s.Cases = append(s.Cases, test)
}

func junitTestCase(test native.TestResult, className, file string) junitCase {
	result := junitCase{Name: test.Name, ClassName: className, File: file, Time: junitTime(test.Seconds)}
	if test.Passed {
		return result
	}
	if test.Skipped {
		result.Skipped = &junitProblem{Message: test.Message}
		return result
	}
	problem := &junitProblem{Message: test.Message, Text: test.Message}
	if test.Trace != "" {
		problem.Text += "\n" + test.Trace
	}
	if test.Assertion {
		problem.Type = "AssertionError"
		result.Failure = problem
	} else {
		result.Error = problem
	}
	return result
}

func junitTime(seconds float64) string {
	return fmt.Sprintf("%.3f", seconds)
}

func (r *junitReport) write() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.suites.Time = junitTime(r.seconds)
	slices.SortStableFunc(r.suites.Suites, func(a, b junitSuite) int { return a.order - b.order })
	data, err := xml.MarshalIndent(r.suites, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(r.path, append([]byte(xml.Header), append(data, '\n')...), 0o644); err != nil {
		return fmt.Errorf("cannot write the JUnit file: %w", err)
	}
	return nil
}
