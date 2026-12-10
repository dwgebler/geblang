package runtime

import "strings"

// DeclaredFunctionName is the unqualified declared name, or Null for an anonymous function.
func DeclaredFunctionName(name string) Value {
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	if name == "" || strings.HasPrefix(name, "<") {
		return Null{}
	}
	return String{Value: name}
}
