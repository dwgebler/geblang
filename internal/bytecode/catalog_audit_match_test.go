package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/parser"
)

// observedShape is a probe's description: a type name and, for collections, the element shapes seen.
type observedShape struct {
	name    string
	isError bool
	args    [][]observedShape
}

func parseObservedShape(text string) observedShape {
	text = strings.TrimSpace(text)
	if name, ok := strings.CutSuffix(text, " <: Error"); ok {
		return observedShape{name: name, isError: true}
	}
	open := strings.IndexByte(text, '<')
	if open < 0 || !strings.HasSuffix(text, ">") {
		return observedShape{name: text}
	}
	shape := observedShape{name: text[:open]}
	for _, part := range splitObservedTop(text[open+1:len(text)-1], ',') {
		var arm []observedShape
		for _, alt := range splitObservedTop(part, '|') {
			if alt = strings.TrimSpace(alt); alt != "" {
				arm = append(arm, parseObservedShape(alt))
			}
		}
		shape.args = append(shape.args, arm)
	}
	return shape
}

func splitObservedTop(text string, sep byte) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '<':
			depth++
		case '>':
			depth--
		case sep:
			if depth == 0 {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, text[start:])
}

var catalogTypeParams = map[string]bool{"T": true, "U": true, "K": true, "V": true, "R": true, "E": true}

var catalogCallableNames = map[string]bool{"func": true, "function": true, "callable": true}

// catalogNumberNames is the catalog's number pseudo-type, which native argument checks also read as any numeric primitive.
var catalogNumberNames = map[string]bool{"int": true, "float": true, "decimal": true}

// catalogNonTypeNames are value kinds that cannot be a Type; typeof renders a class value by its class name, so other names pass.
var catalogNonTypeNames = map[string]bool{"int": true, "float": true, "decimal": true, "string": true, "bool": true, "bytes": true, "list": true, "dict": true, "set": true, "func": true, "function": true, "module": true}

var catalogIterableNames = map[string]bool{"list": true, "set": true, "dict": true, "generator": true, "range": true, "string": true, "Stream": true}

// catalogAuditAllows reports whether an observed probe result fits a catalogued result type.
func catalogAuditAllows(result, observed string) bool {
	ref, err := parser.ParseTypeRef(strings.TrimSpace(result))
	if err != nil || ref == nil {
		return false
	}
	return typeRefAllows(ref, parseObservedShape(observed))
}

func typeRefAllows(ref *ast.TypeRef, have observedShape) bool {
	if ref.Operator == "|" {
		return typeRefAllows(ref.Left, have) || typeRefAllows(ref.Right, have)
	}
	if ref.Operator == "&" {
		return typeRefAllows(ref.Left, have) && typeRefAllows(ref.Right, have)
	}
	name := ref.Name
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		name = name[dot+1:]
	}
	if have.name == "null" {
		return ref.Nullable || name == "null" || name == "void" || name == "any" || catalogTypeParams[name]
	}
	switch {
	case name == "any" || catalogTypeParams[name]:
		return true
	case name == "void" || name == "null":
		return false
	case catalogCallableNames[name] || strings.HasPrefix(ref.Name, "func("):
		return catalogCallableNames[have.name]
	case name == "iterable":
		return catalogIterableNames[have.name]
	case name == "number":
		return catalogNumberNames[have.name]
	case name == "Error" && have.isError:
		return true
	case name == "Type":
		return !catalogNonTypeNames[have.name]
	}
	haveName := have.name
	if dot := strings.LastIndexByte(haveName, '.'); dot >= 0 {
		haveName = haveName[dot+1:]
	}
	if !strings.EqualFold(name, haveName) {
		return false
	}
	if len(ref.Arguments) == 0 || len(have.args) == 0 {
		return true
	}
	argRefs := ref.Arguments
	if len(argRefs) != len(have.args) {
		return true
	}
	for i, arm := range have.args {
		for _, element := range arm {
			if !typeRefAllows(argRefs[i], element) {
				return false
			}
		}
	}
	return true
}

func TestCatalogAuditAllows_ObservedShapes_MatchDeclaredTypes(t *testing.T) {
	cases := []struct {
		result, observed string
		want             bool
	}{
		{"string", "string", true},
		{"?string", "null", true},
		{"string", "null", false},
		{"list<string>", "list<string>", true},
		{"list<string>", "list<int>", false},
		{"list<string>", "list<>", true},
		{"dict<string, int>", "dict<string, int|string>", false},
		{"dict<string, any>", "dict<string, int|list<int>>", true},
		{"list<float>|list<list<float>>", "list<list<float>>", true},
		{"datetime.Instant", "datetime.Instant", true},
		{"Error", "ValueError <: Error", true},
		{"ValueError", "TypeError <: Error", false},
		{"T", "int", true},
		{"func", "function", true},
		{"void", "null", true},
		{"bytes", "string", false},
		{"number", "decimal", true},
		{"number|string", "string", true},
		{"number", "string", false},
		{"?Type", "ProgressBar", true},
		{"Type", "interface", true},
		{"Type", "string", false},
	}
	for _, tc := range cases {
		// Act
		got := catalogAuditAllows(tc.result, tc.observed)

		// Assert
		if got != tc.want {
			t.Errorf("catalogAuditAllows(%q, %q) = %v, want %v", tc.result, tc.observed, got, tc.want)
		}
	}
}
