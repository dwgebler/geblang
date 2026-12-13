package native

import (
	"fmt"
	"path"
	"strings"
)

// ValidateTestPattern reports a malformed test-name glob.
func ValidateTestPattern(pattern string) error {
	if _, err := path.Match(pattern, ""); err != nil {
		return fmt.Errorf("invalid test pattern %q", pattern)
	}
	return nil
}

// TestNameMatches reports whether a case-insensitive glob matches name.
func TestNameMatches(pattern string, name string) bool {
	ok, _ := path.Match(strings.ToLower(pattern), strings.ToLower(name))
	return ok
}

// TestMethodSelected applies method globs and Class.method filters; an empty list selects everything.
func TestMethodSelected(methods []string, filters []string, className string, methodName string) bool {
	if len(methods) > 0 && !anyTestNameMatch(methods, methodName) {
		return false
	}
	if len(filters) == 0 {
		return true
	}
	for _, filter := range filters {
		if strings.Contains(filter, ".") {
			if TestNameMatches(filter, className+"."+methodName) {
				return true
			}
		} else if TestNameMatches(filter, className) || TestNameMatches(filter, methodName) {
			return true
		}
	}
	return false
}

// TestClassMayMatch reports whether any filter could select a method of className.
func TestClassMayMatch(filters []string, className string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, filter := range filters {
		dot := strings.Index(filter, ".")
		if dot < 0 || TestNameMatches(filter[:dot], className) {
			return true
		}
	}
	return false
}

func anyTestNameMatch(patterns []string, name string) bool {
	for _, pattern := range patterns {
		if TestNameMatches(pattern, name) {
			return true
		}
	}
	return false
}
