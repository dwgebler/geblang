package native

import (
	"fmt"
	"strings"

	"geblang/internal/runtime"
	"golang.org/x/mod/semver"
)

func registerSemver(r *Registry) {
	r.Register("semver", "compare", func(args []runtime.Value) (runtime.Value, error) {
		text, err := semverStrings(args, "semver.compare", "a", "b")
		if err != nil {
			return nil, err
		}
		left, err := parseVersion(text[0], "semver.compare")
		if err != nil {
			return nil, err
		}
		right, err := parseVersion(text[1], "semver.compare")
		if err != nil {
			return nil, err
		}
		return runtime.NewInt64(int64(semver.Compare(left, right))), nil
	})
	r.Register("semver", "satisfies", func(args []runtime.Value) (runtime.Value, error) {
		text, err := semverStrings(args, "semver.satisfies", "version", "range")
		if err != nil {
			return nil, err
		}
		version, err := parseVersion(text[0], "semver.satisfies")
		if err != nil {
			return nil, err
		}
		matched, err := versionInRange(version, text[1])
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: matched}, nil
	})
	r.Register("semver", "isValid", func(args []runtime.Value) (runtime.Value, error) {
		text, err := semverStrings(args, "semver.isValid", "version")
		if err != nil {
			return nil, err
		}
		_, ok := canonicalVersion(text[0])
		return runtime.Bool{Value: ok}, nil
	})
}

func semverStrings(args []runtime.Value, label string, names ...string) ([]string, error) {
	if len(args) != len(names) {
		return nil, fmt.Errorf("%s expects (%s)", label, strings.Join(names, ", "))
	}
	out := make([]string, len(args))
	for i, arg := range args {
		text, ok := arg.(runtime.String)
		if !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s %s must be string, got %s", label, names[i], arg.TypeName())}
		}
		out[i] = text.Value
	}
	return out, nil
}

// canonicalVersion spells a version as vMAJOR.MINOR.PATCH, filling in the parts it leaves out.
func canonicalVersion(text string) (string, bool) {
	text = strings.TrimPrefix(text, "v")
	core, suffix := text, ""
	if cut := strings.IndexAny(text, "-+"); cut >= 0 {
		core, suffix = text[:cut], text[cut:]
	}
	if missing := 2 - strings.Count(core, "."); missing > 0 {
		core += strings.Repeat(".0", missing)
	}
	version := "v" + core + suffix
	return version, semver.IsValid(version)
}

func parseVersion(text, label string) (string, error) {
	version, ok := canonicalVersion(text)
	if !ok {
		return "", runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s: invalid version %q", label, text)}
	}
	return version, nil
}

func versionInRange(version, text string) (bool, error) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false, invalidRange(text)
	}
	matched := true
	for i := 0; i < len(fields); i++ {
		bound := strings.TrimLeft(fields[i], "<>=!")
		operator := fields[i][:len(fields[i])-len(bound)]
		if bound == "" && i+1 < len(fields) {
			i++
			bound = fields[i]
		}
		target, ok := canonicalVersion(bound)
		if !ok {
			return false, invalidRange(text)
		}
		order := semver.Compare(version, target)
		var holds bool
		switch operator {
		case "", "=", "==":
			holds = order == 0
		case "!=":
			holds = order != 0
		case "<":
			holds = order < 0
		case "<=":
			holds = order <= 0
		case ">":
			holds = order > 0
		case ">=":
			holds = order >= 0
		default:
			return false, invalidRange(text)
		}
		matched = matched && holds
	}
	return matched, nil
}

func invalidRange(text string) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("semver.satisfies: invalid range %q", text)}
}
