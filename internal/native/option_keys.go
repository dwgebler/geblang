package native

import (
	"errors"
	"fmt"
	"slices"

	"geblang/internal/runtime"
)

// CheckOptionKeys raises ValueError for the first key of opts not in allowed.
func CheckOptionKeys(opts runtime.Dict, label string, allowed []string) error {
	for _, key := range opts.EntryKeys() {
		entry, _ := opts.GetEntry(key)
		name, ok := entry.Key.(runtime.String)
		if ok && slices.Contains(allowed, name.Value) {
			continue
		}
		shown := entry.Key.Inspect()
		if ok {
			shown = fmt.Sprintf("%q", name.Value)
		}
		return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s: unknown option %s", label, shown)}
	}
	return nil
}

// OptionValueError reports an option value of the wrong type or form, with the class an unknown key gets.
func OptionValueError(format string, args ...any) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf(format, args...)}
}

func optionValueErrorFrom(err error) error {
	var classified runtime.ClassifiedError
	if errors.As(err, &classified) {
		return err
	}
	return OptionValueError("%s", err.Error())
}
