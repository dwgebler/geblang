package lsp

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

var (
	typeQualifier = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.`)
	funcTypeShape = regexp.MustCompile(`^func\(.*$`)
)

// comparableReturn reduces a type to the spelling both the catalog and source use; module qualifiers vary by import alias.
func comparableReturn(typ string) string {
	typ = strings.ReplaceAll(strings.TrimSpace(typ), " ", "")
	typ = funcTypeShape.ReplaceAllString(typ, "func")
	return strings.ToLower(typeQualifier.ReplaceAllString(typ, ""))
}

func returnsAgree(catalog, source string) bool {
	c, s := comparableReturn(catalog), comparableReturn(source)
	return c == s || c == "any" || s == "any"
}

// sourceReturnTypes maps "module.func" and "module.Class.method" to declared return types for one stdlib file.
func sourceReturnTypes(path string) (string, map[string]string) {
	src, err := os.ReadFile(path)
	if err != nil {
		return "", nil
	}
	p := parser.New(lexer.New(string(src)))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return "", nil
	}
	module := ""
	out := map[string]string{}
	for _, raw := range prog.Statements {
		if m, ok := raw.(*ast.ModuleStatement); ok {
			module = strings.Join(m.Path, ".")
			continue
		}
		es, ok := raw.(*ast.ExportStatement)
		if !ok {
			continue
		}
		switch s := es.Statement.(type) {
		case *ast.FunctionStatement:
			if s.Name != nil && s.ReturnType != nil {
				out[s.Name.Value] = s.ReturnType.String()
			}
		case *ast.ClassStatement:
			if s.Name == nil {
				continue
			}
			for _, member := range s.Members {
				fn, ok := member.(*ast.FunctionStatement)
				if ok && fn.Name != nil && fn.ReturnType != nil && fn.Name.Value != s.Name.Value {
					out[s.Name.Value+"."+fn.Name.Value] = fn.ReturnType.String()
				}
			}
		}
	}
	return module, out
}

func TestCatalogReturnTypes_StdlibSourceExports_MatchDeclarations(t *testing.T) {
	// Arrange
	root := findStdlibRoot()
	if root == "" {
		t.Skip("stdlib source tree not found")
	}
	catalog := stdlibCatalog()

	// Act
	var drift []string
	walkErr := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".gb") {
			return nil
		}
		module, returns := sourceReturnTypes(p)
		doc, ok := catalog[module]
		if module == "" || !ok {
			return nil
		}
		for member, declared := range returns {
			class, method, isMethod := strings.Cut(member, ".")
			entry, found := doc.Functions[member]
			if isMethod {
				entry, found = doc.ClassMethods[class][method]
			}
			if found && !returnsAgree(entry.Result, declared) {
				drift = append(drift, module+"."+member+": catalog "+entry.Result+", source "+declared)
			}
		}
		return nil
	})
	sort.Strings(drift)

	// Assert
	if walkErr != nil {
		t.Fatalf("walk stdlib: %v", walkErr)
	}
	if len(drift) > 0 {
		t.Fatalf("catalog result types disagree with stdlib source (%d):\n%s", len(drift), strings.Join(drift, "\n"))
	}
}
