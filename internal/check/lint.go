package check

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"geblang/internal/ast"
)

type lintImport struct {
	name    string
	line    int
	column  int
	used    bool
	module  string
	message string
}

// lintProgram runs the package's optional lint rules:
// - unused-import warning (when an `import x` alias is never referenced)
// - unreachable-statement warning (statements after return/throw/break/continue)
// - swallowed-assertion warning (a test assertion inside a try that catches AssertionError)
// - test-cases warning (a @cases decorator or test parameters that cannot work)
func lintProgram(file, source string, program *ast.Program) []Diagnostic {
	diagnostics := []Diagnostic{}
	imports := map[string]*lintImport{}
	// Analysis writes a type of these imports with its module path.
	spelled := map[string]*lintImport{}
	for _, stmt := range program.Statements {
		switch imp := stmt.(type) {
		case *ast.ImportStatement:
			name := imp.ModuleName()
			module := strings.Join(imp.Path, ".")
			imports[strings.ToLower(name)] = &lintImport{
				name:    name,
				line:    imp.Token.Line,
				column:  imp.Token.Column,
				module:  module,
				message: fmt.Sprintf("import %s is not used", module),
			}
			if imp.TypesSpelled {
				spelled[module] = imports[strings.ToLower(name)]
			}
		case *ast.FromImportStatement:
			module := strings.Join(imp.Path, ".")
			for _, item := range imp.Names {
				if item.Name == nil {
					continue
				}
				local := item.Local()
				imports[strings.ToLower(local)] = &lintImport{
					name:    local,
					line:    item.Name.Token.Line,
					column:  item.Name.Token.Column,
					module:  module,
					message: fmt.Sprintf("from %s import %s: %s is not used", module, item.Name.Value, local),
				}
			}
		}
	}
	markUsed := func(name string) {
		if dot := strings.IndexByte(name, '.'); dot >= 0 {
			name = name[:dot]
		}
		if imp, ok := imports[strings.ToLower(name)]; ok {
			imp.used = true
		}
	}
	var markType func(*ast.TypeRef)
	markType = func(ref *ast.TypeRef) {
		if ref == nil {
			return
		}
		markUsed(ref.Name)
		if dot := strings.LastIndexByte(ref.Name, '.'); dot > 0 && spelled[ref.Name[:dot]] != nil {
			spelled[ref.Name[:dot]].used = true
		}
		for _, arg := range ref.NestedTypes() {
			markType(arg)
		}
		markType(ref.Left)
		markType(ref.Right)
	}
	var unreachable []Diagnostic
	var qualifiedLiterals []string
	dynamicReflect := false
	walker := &astVisitor{
		expr: func(expr ast.Expression) {
			switch e := expr.(type) {
			case *ast.Identifier:
				markUsed(e.Value)
			case *ast.StringLiteral:
				if qualifiedNamePattern().MatchString(e.Value) {
					qualifiedLiterals = append(qualifiedLiterals, e.Value)
				}
			}
			if arg, ok := reflectLookupArgument(expr, imports); ok {
				if literal, isLiteral := arg.(*ast.StringLiteral); isLiteral {
					markUsed(literal.Value)
				} else {
					dynamicReflect = true
				}
			}
		},
		typeRef: markType,
		decorator: func(id *ast.Identifier) {
			if id == nil {
				return
			}
			// A decorator only resolves to an import of exactly its name; otherwise it is metadata.
			if strings.Contains(id.Value, ".") {
				markUsed(id.Value)
			} else if imp, ok := imports[strings.ToLower(id.Value)]; ok && imp.name == id.Value {
				imp.used = true
			}
		},
		block: func(block *ast.BlockStatement) {
			unreachable = append(unreachable, lintUnreachableBlock(file, block)...)
		},
	}
	walker.program(program)
	// A lookup by computed name may resolve any "import.member" string the file spells out.
	if dynamicReflect {
		for _, literal := range qualifiedLiterals {
			markUsed(literal)
		}
	}
	allowUnused := allowsUnusedImports(source, program)
	for _, imp := range imports {
		if !imp.used && !allowUnused {
			diagnostics = append(diagnostics, Diagnostic{
				File:     file,
				Line:     imp.line,
				Column:   imp.column,
				Severity: SeverityWarning,
				Rule:     "unused-import",
				Message:  imp.message,
			})
		}
	}
	diagnostics = append(diagnostics, unreachable...)
	diagnostics = append(diagnostics, lintSwallowedAssertions(file, program)...)
	return append(diagnostics, lintTestCases(file, program)...)
}

// reflectLookupArgument returns the name argument of a reflect.function/class/interface/module call.
func reflectLookupArgument(expr ast.Expression, imports map[string]*lintImport) (ast.Expression, bool) {
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.Arguments) == 0 || call.Arguments[0].Name != nil {
		return nil, false
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil {
		return nil, false
	}
	switch selector.Name.Value {
	case "function", "class", "interface", "module":
	default:
		return nil, false
	}
	object, ok := selector.Object.(*ast.Identifier)
	if !ok {
		return nil, false
	}
	if imp, found := imports[strings.ToLower(object.Value)]; !found || imp.module != "reflect" {
		return nil, false
	}
	return call.Arguments[0].Value, true
}

var (
	qualifiedNamePattern  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\.[A-Za-z_][A-Za-z0-9_.]*$`) })
	docBlockPattern       = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?s)/\*\*.*?\*/`) })
	allowUnusedImportsTag = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?m)^[ \t]*(?:/\*\*)?[ \t]*\*?[ \t]*@allowUnusedImports\b`)
	})
)

// allowsUnusedImports reports whether a doc block before the first statement carries @allowUnusedImports.
func allowsUnusedImports(source string, program *ast.Program) bool {
	head := source
	if len(program.Statements) > 0 {
		line, _ := statementPosition(program.Statements[0])
		head = linePrefix(source, line)
	}
	for _, block := range docBlockPattern().FindAllString(head, -1) {
		if allowUnusedImportsTag().MatchString(block) {
			return true
		}
	}
	return false
}

func linePrefix(source string, line int) string {
	offset := 0
	for i := 1; i < line; i++ {
		next := strings.IndexByte(source[offset:], '\n')
		if next < 0 {
			return source
		}
		offset += next + 1
	}
	return source[:offset]
}

func lintUnreachableBlock(file string, block *ast.BlockStatement) []Diagnostic {
	var diagnostics []Diagnostic
	terminated := false
	for _, stmt := range block.Statements {
		if terminated {
			line, column := statementPosition(stmt)
			diagnostics = append(diagnostics, Diagnostic{
				File:     file,
				Line:     line,
				Column:   column,
				Severity: SeverityWarning,
				Rule:     "unreachable",
				Message:  "statement is unreachable",
			})
			continue
		}
		terminated = statementTerminates(stmt)
	}
	return diagnostics
}

func statementTerminates(stmt ast.Statement) bool {
	switch s := stmt.(type) {
	case *ast.ReturnStatement:
		return true
	case *ast.SimpleStatement:
		return s.Kind == "break" || s.Kind == "continue" || s.Kind == "throw"
	case *ast.ExportStatement:
		return statementTerminates(s.Statement)
	default:
		return false
	}
}

func statementPosition(stmt ast.Statement) (int, int) {
	switch s := stmt.(type) {
	case *ast.ExportStatement:
		return s.Token.Line, s.Token.Column
	case *ast.ImportStatement:
		return s.Token.Line, s.Token.Column
	case *ast.FromImportStatement:
		return s.Token.Line, s.Token.Column
	case *ast.DeclarationStatement:
		return s.Token.Line, s.Token.Column
	case *ast.DestructuringStatement:
		return s.Token.Line, s.Token.Column
	case *ast.ExpressionStatement:
		return s.Token.Line, s.Token.Column
	case *ast.ReturnStatement:
		return s.Token.Line, s.Token.Column
	case *ast.YieldStatement:
		return s.Token.Line, s.Token.Column
	case *ast.SimpleStatement:
		return s.Token.Line, s.Token.Column
	case *ast.IfStatement:
		return s.Token.Line, s.Token.Column
	case *ast.WhileStatement:
		return s.Token.Line, s.Token.Column
	case *ast.ForStatement:
		return s.Token.Line, s.Token.Column
	case *ast.FunctionStatement:
		return s.Token.Line, s.Token.Column
	case *ast.ClassStatement:
		return s.Token.Line, s.Token.Column
	case *ast.TryStatement:
		return s.Token.Line, s.Token.Column
	case *ast.MatchStatement:
		return s.Token.Line, s.Token.Column
	case *ast.InitStatement:
		return s.Token.Line, s.Token.Column
	case *ast.WithStatement:
		return s.Token.Line, s.Token.Column
	case *ast.SelectStatement:
		return s.Token.Line, s.Token.Column
	case *ast.DelStatement:
		return s.Token.Line, s.Token.Column
	case *ast.EnumStatement:
		return s.Token.Line, s.Token.Column
	case *ast.InterfaceStatement:
		return s.Token.Line, s.Token.Column
	case *ast.TypeAliasStatement:
		return s.Token.Line, s.Token.Column
	case *ast.ModuleStatement:
		return s.Token.Line, s.Token.Column
	default:
		return 0, 0
	}
}
