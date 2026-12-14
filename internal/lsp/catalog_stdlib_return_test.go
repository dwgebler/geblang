package lsp

import (
	"fmt"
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
	callableAlias = regexp.MustCompile(`\b(callable|function)\b`)
)

// comparableReturn reduces a type to the spelling both the catalog and source use; module qualifiers vary by import alias.
func comparableReturn(typ string) string {
	typ = strings.ReplaceAll(strings.TrimSpace(typ), " ", "")
	typ = funcTypeShape.ReplaceAllString(typ, "func")
	typ = callableAlias.ReplaceAllString(typ, "func")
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

// catalogParam is one catalog parameter spelled "type name", "...type name" or "type name = default".
type catalogParam struct {
	typ, name        string
	optional, spread bool
}

func parseCatalogParam(text string) catalogParam {
	text = strings.TrimSpace(text)
	var p catalogParam
	if head, _, ok := strings.Cut(text, "="); ok {
		p.optional = true
		text = strings.TrimSpace(head)
	}
	if strings.Contains(text, "...") {
		p.spread = true
		text = strings.TrimSpace(strings.Replace(text, "...", " ", 1))
	}
	if i := strings.LastIndexAny(text, " \t"); i >= 0 {
		p.typ, p.name = strings.TrimSpace(text[:i]), text[i+1:]
	} else {
		p.typ = text
	}
	return p
}

func sourceParam(param ast.Parameter) catalogParam {
	p := catalogParam{optional: param.Default != nil, spread: param.Variadic}
	if param.Name != nil {
		p.name = param.Name.Value
	}
	if param.Type != nil {
		p.typ = param.Type.String()
	}
	return p
}

// paramsDrift describes how a catalog parameter list differs from the source declaration, or "" when they agree.
func paramsDrift(catalog []string, source []ast.Parameter) string {
	if len(catalog) != len(source) {
		return fmt.Sprintf("catalog has %d parameters, source %d", len(catalog), len(source))
	}
	for i, raw := range catalog {
		c, s := parseCatalogParam(raw), sourceParam(source[i])
		switch {
		case c.name != s.name:
			return fmt.Sprintf("parameter %d named %q in catalog, %q in source", i+1, c.name, s.name)
		case c.optional != s.optional:
			return fmt.Sprintf("parameter %s optional in catalog=%v, source=%v", s.name, c.optional, s.optional)
		case c.spread != s.spread:
			return fmt.Sprintf("parameter %s variadic in catalog=%v, source=%v", s.name, c.spread, s.spread)
		case s.typ != "" && !returnsAgree(c.typ, s.typ):
			return fmt.Sprintf("parameter %s typed %q in catalog, %q in source", s.name, c.typ, s.typ)
		}
	}
	return ""
}

// sourceParameterLists maps "func" and "Class.method" to declared parameters for one stdlib file.
func sourceParameterLists(path string) (string, map[string][]ast.Parameter) {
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
	out := map[string][]ast.Parameter{}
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
			if s.Name != nil {
				out[s.Name.Value] = s.Parameters
			}
		case *ast.ClassStatement:
			if s.Name == nil {
				continue
			}
			for _, member := range s.Members {
				if fn, ok := member.(*ast.FunctionStatement); ok && fn.Name != nil && fn.Name.Value != s.Name.Value {
					out[s.Name.Value+"."+fn.Name.Value] = fn.Parameters
				}
			}
		}
	}
	return module, out
}

func TestCatalogParameters_StdlibSourceExports_MatchDeclarations(t *testing.T) {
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
		module, lists := sourceParameterLists(p)
		doc, ok := catalog[module]
		if module == "" || !ok {
			return nil
		}
		for member, params := range lists {
			class, method, isMethod := strings.Cut(member, ".")
			entry, found := doc.Functions[member]
			if isMethod {
				entry, found = doc.ClassMethods[class][method]
			}
			if !found || len(entry.Alternates) > 0 {
				continue
			}
			if why := paramsDrift(entry.Params, params); why != "" {
				drift = append(drift, module+"."+member+": "+why)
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
		t.Fatalf("catalog parameters disagree with stdlib source (%d):\n%s", len(drift), strings.Join(drift, "\n"))
	}
}
