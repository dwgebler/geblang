package native

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"
)

// check rejects unknown methods on these types, so a method the dispatch handles must be listed.
func TestValueTypeMethods_ListEveryDispatchedMethod(t *testing.T) {
	// Arrange
	dispatch := map[string]string{
		"DateTimeInstantMethod":  "datetime.Instant",
		"DateTimeDurationMethod": "datetime.Duration",
		"DateTimeZoneMethod":     "datetime.Zone",
	}
	file, err := parser.ParseFile(token.NewFileSet(), "native_datetime.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || dispatch[fn.Name.Name] == "" {
			continue
		}
		typeName := dispatch[fn.Name.Name]
		delete(dispatch, fn.Name.Name)

		// Act
		handled := dispatchedNames(fn)
		listed, _ := ValueTypeMethods(typeName)

		// Assert
		want := slices.Sorted(slices.Values(listed))
		if slices.Sort(handled); !slices.Equal(handled, want) {
			t.Errorf("%s dispatches %v, lists %v", typeName, handled, want)
		}
	}
	if len(dispatch) != 0 {
		t.Fatalf("dispatch functions not found: %v", dispatch)
	}
}

func dispatchedNames(fn *ast.FuncDecl) []string {
	var names []string
	ast.Inspect(fn, func(node ast.Node) bool {
		sw, ok := node.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		if tag, ok := sw.Tag.(*ast.Ident); !ok || tag.Name != "name" {
			return true
		}
		for _, clause := range sw.Body.List {
			for _, expr := range clause.(*ast.CaseClause).List {
				if lit, ok := expr.(*ast.BasicLit); ok {
					if name, err := strconv.Unquote(lit.Value); err == nil {
						names = append(names, name)
					}
				}
			}
		}
		return false
	})
	return names
}
