package runtime

import (
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/parser"
)

var signatureTypeStrings sync.Map

// IsSignatureTypeString reports whether s, after an optional leading ?, is one function signature type such as func(int): int | string.
func IsSignatureTypeString(s string) bool {
	s = strings.TrimPrefix(strings.TrimSpace(s), "?")
	open := strings.IndexByte(s, '(')
	if open <= 0 || !ast.IsCallableTypeName(strings.TrimSpace(s[:open])) {
		return false
	}
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				rest := strings.TrimSpace(s[i+1:])
				return rest == "" || strings.HasPrefix(rest, ":")
			}
		}
	}
	return false
}

// SplitTypeString splits s at sep outside <...> and (...); a | or & after a top-level signature return belongs to that return.
func SplitTypeString(s string, sep byte) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '<', '(':
			depth++
		case '>', ')':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 && sep != ',' {
				return append(parts, ungroupBranch(s[start:], sep))
			}
		default:
			if c == sep && depth == 0 {
				parts = append(parts, ungroupBranch(s[start:i], sep))
				start = i + 1
			}
		}
	}
	return append(parts, ungroupBranch(s[start:], sep))
}

func ungroupBranch(s string, sep byte) string {
	s = strings.TrimSpace(s)
	if sep == ',' {
		return s
	}
	if inner, ok := TypeGroupInner(s); ok {
		return inner
	}
	return s
}

// TypeGroupInner returns the type inside parentheses that enclose all of s.
func TypeGroupInner(s string) (string, bool) {
	if !strings.HasPrefix(s, "(") || !strings.HasSuffix(s, ")") {
		return "", false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(s)-1 {
				return "", false
			}
		}
	}
	return strings.TrimSpace(s[1 : len(s)-1]), true
}

func ParseSignatureTypeString(s string) *ast.TypeRef {
	if !IsSignatureTypeString(s) {
		return nil
	}
	if ref, ok := signatureTypeStrings.Load(s); ok {
		return ref.(*ast.TypeRef)
	}
	ref, err := parser.ParseTypeRef(s)
	if err != nil || !ref.Signature {
		return nil
	}
	signatureTypeStrings.Store(s, ref)
	return ref
}
