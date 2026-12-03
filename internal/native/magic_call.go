package native

import (
	"fmt"
	"strings"

	"geblang/internal/runtime"
)

func isDeclaredDictType(typ string) bool {
	typ = strings.ToLower(strings.TrimSpace(strings.Trim(typ, "?")))
	if typ == "dict" {
		return true
	}
	if !strings.HasPrefix(typ, "dict<") {
		return false
	}
	depth := 0
	for i, r := range typ {
		switch r {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				return i == len(typ)-1
			}
		}
	}
	return false
}

// SplitSignatureKey splits a comma-joined overload signature key into parameter types, keeping generic arguments whole.
func SplitSignatureKey(key string) []string {
	if key == "" {
		return nil
	}
	var parts []string
	depth, start := 0, 0
	for i, r := range key {
		switch r {
		case '<', '(':
			depth++
		case '>', ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, key[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, key[start:])
}

// MagicCallHookArgs shapes the arguments for a __call or __callStatic hook from the parameter types of its declared overloads.
func MagicCallHookArgs(className, name, hook string, overloads [][]string, args []runtime.Value, names []string) ([]runtime.Value, error) {
	positional := make([]runtime.Value, 0, len(args))
	named := runtime.NewDict()
	hasNamed := false
	for i, value := range args {
		if i >= len(names) || names[i] == "" {
			positional = append(positional, value)
			continue
		}
		key := runtime.String{Value: names[i]}
		if _, dup := named.GetEntry(DictKey(key)); dup {
			return nil, fmt.Errorf("%s.%s parameter %s passed more than once", className, name, names[i])
		}
		named.PutEntry(DictKey(key), runtime.DictEntry{Key: key, Value: value})
		hasNamed = true
	}
	listForm, namedForm, bothForm := false, false, false
	for _, params := range overloads {
		switch len(params) {
		case 2:
			if isDeclaredDictType(params[1]) {
				namedForm = true
			} else {
				listForm = true
			}
		case 3:
			if isDeclaredDictType(params[2]) {
				bothForm = true
			}
		}
	}
	label := runtime.String{Value: name}
	list := &runtime.List{Elements: positional}
	switch {
	case !hasNamed && (listForm || !bothForm):
		return []runtime.Value{label, list}, nil
	case len(positional) == 0 && namedForm:
		return []runtime.Value{label, named}, nil
	case bothForm:
		return []runtime.Value{label, list, named}, nil
	}
	return nil, MagicCallNamedArgsError(className, name, hook)
}

// MagicCallNamedArgsError rejects named arguments bound for a __call or __callStatic hook that declares no dict parameter to receive them.
func MagicCallNamedArgsError(className, name, hook string) error {
	return runtime.ClassifiedError{Class: "RuntimeError", Message: fmt.Sprintf("%s.%s is handled by %s, which does not accept named arguments; declare %s(string name, list<any> args, dict<string, any> named) to accept them", className, name, hook, hook)}
}
