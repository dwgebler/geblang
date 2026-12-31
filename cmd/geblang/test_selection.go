package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"geblang/internal/native"
)

type testSelection struct {
	tags    []string
	classes []string
	methods []string
	filters []string
}

func (s testSelection) active() bool {
	return len(s.tags) > 0 || len(s.classes) > 0 || len(s.methods) > 0 || len(s.filters) > 0
}

func (s testSelection) validate() error {
	for _, group := range [][]string{s.classes, s.methods, s.filters} {
		for _, pattern := range group {
			if err := native.ValidateTestPattern(pattern); err != nil {
				return fmt.Errorf("geblang test: %v", err)
			}
		}
	}
	return nil
}

func (s testSelection) classSelected(name string) bool {
	if len(s.classes) > 0 {
		matched := false
		for _, pattern := range s.classes {
			if native.TestNameMatches(pattern, name) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return native.TestClassMayMatch(s.filters, name)
}

func (s testSelection) args() []string {
	out := []string{}
	for _, pair := range []struct {
		flag   string
		values []string
	}{{"--tag", s.tags}, {"--class", s.classes}, {"--method", s.methods}, {"--filter", s.filters}} {
		for _, value := range pair.values {
			out = append(out, pair.flag, value)
		}
	}
	return out
}

func geblangStringList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, strconv.Quote(value))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// discoverTestPaths keeps argument order, runs a file named twice once, and records the path each file's ledger is found from.
func discoverTestPaths(paths []string) ([]string, map[string]string, error) {
	files := []string{}
	roots := map[string]string{}
	seen := map[string]bool{}
	for _, path := range paths {
		found, err := discoverTestFiles(path)
		if err != nil {
			return nil, nil, err
		}
		for _, file := range found {
			abs, err := filepath.Abs(file)
			if err != nil {
				return nil, nil, err
			}
			if seen[abs] {
				continue
			}
			seen[abs] = true
			files = append(files, file)
			roots[file] = path
		}
	}
	return files, roots, nil
}

func validateDivergencesByRoot(files []string, annotations map[string]string, roots map[string]string) error {
	order := []string{}
	grouped := map[string][]string{}
	for _, file := range files {
		root := roots[file]
		if _, ok := grouped[root]; !ok {
			order = append(order, root)
		}
		grouped[root] = append(grouped[root], file)
	}
	for _, root := range order {
		ledger, err := loadDivergenceLedger(root)
		if err != nil {
			return err
		}
		if err := validateDivergences(grouped[root], annotations, ledger); err != nil {
			return err
		}
	}
	return nil
}
